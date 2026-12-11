package clientapp

import (
	"reflect"
	"testing"
	"time"

	"icontext/internal/pathsel"
)

func TestRTTHistoryKeepsLast60PollsInMilliseconds(t *testing.T) {
	app := &App{}
	for sample := 1; sample <= 75; sample++ {
		path := pathsel.PathLAN
		if sample > 50 {
			path = pathsel.PathRelay
		}
		got := app.sampleRTT(pathsel.Status{Path: path, RTT: time.Duration(sample) * 1250 * time.Microsecond})
		if len(got) != min(sample, 60) || got[len(got)-1] != float64(sample)*1.25 {
			t.Fatalf("incorrect history after poll %d: %v", sample, got)
		}
	}
	if app.rttSamplesMS[0] != 20 || app.rttSamplesMS[59] != 93.75 {
		t.Fatalf("history lost order or precision: %v", app.rttSamplesMS)
	}
}

func TestRTTHistorySkipsUnavailableSamplesAndReturnsSnapshots(t *testing.T) {
	app := &App{}
	if got := app.Status().RTTSamplesMS; got == nil || len(got) != 0 {
		t.Fatalf("first status must expose an empty array: %v", got)
	}
	app.sampleRTT(pathsel.Status{Path: pathsel.PathLAN, RTT: 2500 * time.Microsecond})
	for _, connection := range []pathsel.Status{
		{Path: pathsel.PathOffline, RTT: time.Second},
		{Path: pathsel.PathLAN},
		{Path: pathsel.PathRelay, RTT: -time.Second},
	} {
		got := app.sampleRTT(connection)
		if !reflect.DeepEqual(got, []float64{2.5}) {
			t.Fatalf("unavailable RTT polluted history: %v", got)
		}
	}
	status := app.Status()
	status.RTTSamplesMS[0] = 999
	if app.Status().RTTSamplesMS[0] != 2.5 {
		t.Fatal("status exposed mutable RTT history")
	}
}

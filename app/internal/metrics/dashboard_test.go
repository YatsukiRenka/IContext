package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDashboardContractGolden(t *testing.T) {
	client, count := newFixture(t, "")
	value, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, value, err)
	actual, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/dashboard.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(actual), bytes.TrimSpace(want)) {
		t.Fatalf("contract JSON mismatch:\n%s", actual)
	}
	if count.Load() != 22 {
		t.Fatalf("queries = %d, want 22", count.Load())
	}
}

func TestDashboardPartialFailure(t *testing.T) {
	client, _ := newFixture(t, "sum(icontext_collection_rows)")
	value, err := client.Dashboard(context.Background(), "1h")
	if err != nil {
		t.Fatal(err)
	}
	if len(value.Errors) != 1 || !strings.Contains(value.Errors["kpi.chunks"], "fake query failure") {
		t.Fatalf("partial errors = %v", value.Errors)
	}
	if value.KPI.Chunks != 0 || value.KPI.Codebases != 2 || value.KPI.TokensTotal != 1234 || len(value.Series.TokenRate) != 2 {
		t.Fatalf("partial failure discarded successful metrics: %+v", value.KPI)
	}
	if !value.Sources.Prometheus || len(value.Codebases) != 2 || value.Codebases[0].WriteRate != 2.5 {
		t.Fatal("partial failure discarded sources or codebases")
	}
}

func TestDashboardInvalidRange(t *testing.T) {
	client, count := newFixture(t, "")
	for _, value := range []string{"", "5m", "1d", "1H", " 1h", "8d"} {
		if _, err := client.Dashboard(context.Background(), value); !errors.Is(err, ErrInvalidRange) {
			t.Fatalf("range %q: %v", value, err)
		}
	}
	if count.Load() != 0 {
		t.Fatal("invalid ranges sent queries")
	}
}

func TestDashboardCacheExpiryAndIsolation(t *testing.T) {
	client, count := newFixture(t, "")
	var clock atomic.Int64
	clock.Store(fixtureTime.UnixNano())
	client.now = func() time.Time { return time.Unix(0, clock.Load()) }
	first, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, first, err)
	clock.Add(int64(5*time.Second - time.Nanosecond))
	second, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, second, err)
	if !reflect.DeepEqual(first, second) || count.Load() != 22 {
		t.Fatal("cache missed before five seconds")
	}
	second.Errors["mutated"] = "caller mutation"
	second.Codebases[0].Chunks = -1
	second.Series.TokenRate[0][1] = -1
	unchanged, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, unchanged, err)
	if !reflect.DeepEqual(first, unchanged) {
		t.Fatal("caller mutation changed cached data")
	}
	other, err := client.Dashboard(context.Background(), "6h")
	requireDashboard(t, other, err)
	if other.Range != "6h" || count.Load() != 44 {
		t.Fatal("cache was shared across ranges")
	}
	clock.Add(1)
	refreshed, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, refreshed, err)
	if count.Load() != 66 || !refreshed.UpdatedAt.Equal(first.UpdatedAt.Add(5*time.Second)) {
		t.Fatal("cache did not refresh at five seconds")
	}
}

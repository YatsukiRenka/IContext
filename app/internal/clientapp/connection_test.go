package clientapp

import (
	"context"
	"errors"
	"testing"

	"icontext/internal/tunnel"
)

func TestDialObservationKeepsPathsSeparate(t *testing.T) {
	run := &runtime{ctx: context.Background()}
	failure := errors.New("fake TLS verification failure")
	_, err := run.observeDial("192.0.2.1:27200", false, func() (*tunnel.Session, error) {
		if run.dialing != 1 {
			t.Fatal("pending dial not visible")
		}
		return nil, failure
	})
	if !errors.Is(err, failure) || run.lanPath.LastError != failure.Error() || run.lanPath.Address != "" || run.dialing != 0 {
		t.Fatalf("LAN observation = %+v", run.lanPath)
	}
	_, err = run.observeDial("127.0.0.1:27210", true, func() (*tunnel.Session, error) { return &tunnel.Session{}, nil })
	if err != nil || run.relayPath.Address != "127.0.0.1:27210" || run.relayPath.LastError != "" || run.lanPath.LastError != failure.Error() {
		t.Fatalf("relay = %+v; LAN = %+v", run.relayPath, run.lanPath)
	}
	run.observeDial("192.0.2.2:27200", false, func() (*tunnel.Session, error) { return &tunnel.Session{}, nil })
	if run.lanPath.Address != "192.0.2.2:27200" || run.lanPath.LastError != "" {
		t.Fatal("verified LAN dial did not clear previous failure")
	}
	run.observeDial("192.0.2.3:27200", false, func() (*tunnel.Session, error) { return nil, context.Canceled })
	if run.lanPath.LastError != "" {
		t.Fatal("cancelled racing dial replaced valid LAN status")
	}
}

func TestRuntimeReportsConnectingAndPathErrors(t *testing.T) {
	run := &runtime{ctx: context.Background(), dialing: 1, lanPath: PathStatus{LastError: "fake LAN failure"}}
	var status Status
	run.status(&status)
	if !status.Connecting || status.LAN.LastError != "fake LAN failure" {
		t.Fatalf("status = %+v", status)
	}
}

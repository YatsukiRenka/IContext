package clientapp

import (
	"strings"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/pathsel"
)

func TestPathAndListenerTransitionsKeepAddressesAndSuppressRepeats(t *testing.T) {
	var lines []string
	events := applog.NewRecorder(func(line string) { lines = append(lines, line) })
	events.Remember("fake-listener-secret")
	observe := pathTransitions(events)
	for _, status := range []pathsel.Status{
		{Path: "offline"}, {Path: "offline"},
		{Path: "relay", Address: "127.0.0.1:27210"},
		{Path: "relay", Address: "127.0.0.1:27210", RTT: time.Millisecond},
		{Path: "lan", Address: "192.0.2.1:27200"},
		{Path: "offline"}, {Path: "offline"},
	} {
		observe(status)
	}
	run := &runtime{events: events}
	listener := ListenerStatus{Port: 19530, Enabled: true, LastError: "port busy fake-listener-secret"}
	run.logListener("milvus", listener)
	run.logListener("milvus", listener)
	listener.Listening, listener.LastError = true, ""
	run.logListener("milvus", listener)
	if len(lines) != 6 {
		t.Fatalf("expected six transitions, got %d", len(lines))
	}
	for index, want := range []string{`path offline address=""`, `path relay address="127.0.0.1:27210"`, `path lan address="192.0.2.1:27200"`, `path offline address="192.0.2.1:27200"`, "listener milvus enabled=true listening=false address=127.0.0.1:19530 error=port busy [redacted]", "listener milvus enabled=true listening=true"} {
		if !strings.Contains(lines[index], want) {
			t.Fatalf("transition %d missing %q", index, want)
		}
	}
}

package indexer

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInterruptedSnapshotWhileChildLivesFinishesDone(t *testing.T) {
	fixture := newFixture(t, "hang")
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.Percent == 20 })
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{
		Status: "indexfailed", Percent: 55, Files: 5, Chunks: 16, Updated: "external-restart",
		ErrorMessage: "Indexing was interrupted (MCP server restarted)",
	})
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return terminal(status) || status.Percent == 55 })
	if status.State != Indexing {
		t.Fatalf("external restart mark killed a live indexing job: %+v", status)
	}
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 9, Chunks: 24, Updated: "complete"})
	status = waitStatus(t, fixture.indexer, terminal)
	if status.State != Done || status.Chunks != 24 {
		t.Fatalf("live child did not finish after external interference: %+v", status)
	}
}

func TestInterruptedSnapshotNoProgressTimesOutAfter120Seconds(t *testing.T) {
	fixture := newFixture(t, "hang")
	var seconds atomic.Int64
	base := time.Now()
	fixture.indexer.options.Now = func() time.Time { return base.Add(time.Duration(seconds.Load()) * time.Second) }
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.Percent == 20 })
	entry := snapshotEntry{Status: "indexfailed", Percent: 55, Updated: "restart", ErrorMessage: "Indexing was interrupted (MCP server restarted)"}
	writeFakeSnapshot(fixture.snapshot, fixture.path, entry)
	waitStatus(t, fixture.indexer, func(status Status) bool { return terminal(status) || status.Percent == 55 })
	seconds.Store(119)
	// A different process rewriting only the restart timestamp is not progress.
	entry.Updated = "another-restart"
	writeFakeSnapshot(fixture.snapshot, fixture.path, entry)
	time.Sleep(30 * time.Millisecond)
	if status := fixture.indexer.Status(); status.State != Indexing {
		t.Fatalf("failed before 120 seconds: %+v", status)
	}
	seconds.Store(120)
	status := waitStatus(t, fixture.indexer, terminal)
	if status.State != Failed || !strings.Contains(status.Message, "\u5176\u4ed6 claude-context \u8fdb\u7a0b") || !strings.Contains(status.Message, "120") {
		t.Fatalf("interference timeout not explained: %+v", status)
	}
}

func TestInterruptedSnapshotProgressResetsTimeout(t *testing.T) {
	fixture := newFixture(t, "hang")
	var seconds atomic.Int64
	base := time.Now()
	fixture.indexer.options.Now = func() time.Time { return base.Add(time.Duration(seconds.Load()) * time.Second) }
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.Percent == 20 })
	entry := snapshotEntry{Status: "indexfailed", Percent: 55, ErrorMessage: "Indexing was interrupted (MCP server restarted)"}
	writeFakeSnapshot(fixture.snapshot, fixture.path, entry)
	waitStatus(t, fixture.indexer, func(status Status) bool { return terminal(status) || status.Percent == 55 })
	seconds.Store(100)
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexing", Percent: 65, Files: 6, Chunks: 19, Updated: "progress"})
	waitStatus(t, fixture.indexer, func(status Status) bool { return terminal(status) || status.Percent == 65 })
	entry.Percent, entry.Files, entry.Chunks = 65, 6, 19
	writeFakeSnapshot(fixture.snapshot, fixture.path, entry)
	time.Sleep(30 * time.Millisecond)
	seconds.Store(200)
	time.Sleep(30 * time.Millisecond)
	if status := fixture.indexer.Status(); status.State != Indexing {
		t.Fatalf("snapshot progress did not reset timeout: %+v", status)
	}
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 9, Chunks: 24, Updated: "complete"})
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Done {
		t.Fatalf("progressing job failed: %+v", status)
	}
}

func TestStderrProcessedFilesKeepsInterruptedJobAlive(t *testing.T) {
	fixture := newFixture(t, "interrupted_stderr")
	fixture.indexer.options.InterferenceTimeout = 150 * time.Millisecond
	fixture.start(t, false)
	status := waitStatus(t, fixture.indexer, terminal)
	if status.State != Done || status.Chunks != 24 {
		t.Fatalf("child stderr progress did not keep job alive: %+v", status)
	}
}

func TestOtherIndexFailedIsImmediatelyTerminal(t *testing.T) {
	fixture := newFixture(t, "hang")
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.Percent == 20 })
	message := "Milvus insert failed: fake failure"
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexfailed", Percent: 55, ErrorMessage: message})
	status := waitStatus(t, fixture.indexer, terminal)
	if status.State != Failed || !strings.Contains(status.Message, message) {
		t.Fatalf("non-interrupted failure not terminal: %+v", status)
	}
}

func TestInterruptedBaselineStillTimesOutWithoutNewSnapshot(t *testing.T) {
	fixture := newFixture(t, "interrupted_stall")
	var seconds atomic.Int64
	base := time.Now()
	fixture.indexer.options.Now = func() time.Time { return base.Add(time.Duration(seconds.Load()) * time.Second) }
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexfailed", Percent: 55, ErrorMessage: "Indexing was interrupted (MCP server restarted)"})
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return terminal(status) || status.Percent == 55 })
	seconds.Store(120)
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Failed || !strings.Contains(status.Message, "120") {
		t.Fatalf("unchanged baseline restart mark bypassed timeout: %+v", status)
	}
}

func TestInterruptedMarkDoesNotMaskChildExit(t *testing.T) {
	fixture := newFixture(t, "interrupted_exit")
	fixture.start(t, false)
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Failed || !strings.Contains(status.Message, "\u9000\u51fa") {
		t.Fatalf("restart mark hid child exit: %+v", status)
	}
}

func TestDiagnosticsLivenessOnlyUsesProcessedFilesLines(t *testing.T) {
	fixture := newFixture(t, "hang")
	now := time.Now()
	capture := &diagnostics{events: fixture.indexer.events, now: func() time.Time { return now }}
	for _, line := range []string{"ordinary diagnostic", "Processed not-a-number/9 files", "Processing batch 2"} {
		fmt.Fprintln(capture, line)
	}
	if !capture.ProgressAt().IsZero() {
		t.Fatal("unrelated stderr kept interrupted job alive")
	}
	capture.Write([]byte("[BACKGROUND-INDEX] Processed 6/"))
	capture.Write([]byte("10 files\r\n"))
	if !capture.ProgressAt().Equal(now) {
		t.Fatal("split stderr progress line lost liveness")
	}
}

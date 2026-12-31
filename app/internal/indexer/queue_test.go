package indexer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func queueFixture(t *testing.T, firstScenario string) (*fixture, []string, chan string) {
	t.Helper()
	fixture := newFixture(t, firstScenario)
	paths := []string{fixture.path, filepath.Join(filepath.Dir(fixture.path), "second"), filepath.Join(filepath.Dir(fixture.path), "third")}
	for _, path := range paths[1:] {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	order := make(chan string, 8)
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		path := fixture.indexer.Status().Path
		if fixture.indexer.Status().State == Starting {
			order <- path
		}
		scenario := "happy"
		if path == paths[0] {
			scenario = firstScenario
		}
		return fixtureCommand(environment, scenario, fixture.snapshot, path)
	}
	return fixture, paths, order
}

func TestQueueOrderAndAlreadyIndexedMovesOn(t *testing.T) {
	fixture, paths, order := queueFixture(t, "happy")
	fixture.indexer.options.KnownIndexed = func(_ context.Context, path string) (int64, bool) { return 71, path == paths[1] }
	if err := fixture.indexer.Start(t.Context(), paths, false); err != nil {
		t.Fatal(err)
	}
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 3 && terminal(status) })
	if len(status.Queue) != 0 || status.Recent[0].Path != paths[0] || status.Recent[1].State != AlreadyIndexed || status.Recent[1].Chunks != 71 || status.Recent[2].Path != paths[2] || status.State != Done {
		t.Fatalf("queue result = %+v", status)
	}
	if len(order) != 2 || <-order != paths[0] || <-order != paths[2] {
		t.Fatal("MCP jobs were not serial or an indexed path spawned")
	}
	status.Recent[0].Path = "mutated"
	if fixture.indexer.Status().Recent[0].Path == "mutated" {
		t.Fatal("status leaked internal history")
	}
}

func TestQueueRejectsDuplicatesAtomically(t *testing.T) {
	fixture, paths, _ := queueFixture(t, "hang")
	if err := fixture.indexer.Start(t.Context(), paths[:2], false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	for _, path := range []string{strings.ToUpper(paths[0]) + string(filepath.Separator), paths[1]} {
		err := fixture.indexer.Start(t.Context(), []string{paths[2], path}, true)
		var batch *BatchError
		if !errors.Is(err, ErrRunning) || !errors.As(err, &batch) || len(batch.Reasons) != 1 {
			t.Fatalf("duplicate = %v", err)
		}
		if got := fixture.indexer.Status().Queue; !reflect.DeepEqual(got, paths[1:2]) {
			t.Fatalf("partial batch accepted: %v", got)
		}
	}
	fixture.indexer.CancelAll()
	if err := fixture.indexer.Start(t.Context(), []string{paths[0], filepath.Join(paths[0], ".")}, false); !errors.Is(err, ErrRunning) {
		t.Fatalf("batch duplicate = %v", err)
	}
}

func TestCancelCurrentContinuesQueue(t *testing.T) {
	fixture, paths, order := queueFixture(t, "hang")
	if err := fixture.indexer.Start(t.Context(), paths[:2], false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	fixture.indexer.Cancel()
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if status.Recent[0].State != Canceled || status.Recent[1].State != Done || status.Path != paths[1] {
		t.Fatalf("cancel then continue = %+v", status)
	}
	if len(order) != 2 || <-order != paths[0] || <-order != paths[1] {
		t.Fatal("cancel skipped next job")
	}
}

func TestCancelAllClearsPendingWithoutSpawning(t *testing.T) {
	fixture, paths, order := queueFixture(t, "hang")
	if err := fixture.indexer.Start(t.Context(), paths, false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	fixture.indexer.CancelAll()
	status := fixture.indexer.Status()
	if status.State != Canceled || len(status.Queue) != 0 || len(status.Recent) != 3 || len(order) != 1 {
		t.Fatalf("cancel all = %+v", status)
	}
	for _, result := range status.Recent {
		if result.State != Canceled {
			t.Fatal("pending cancellation lost its result")
		}
	}
	if err := fixture.indexer.Start(t.Context(), paths[1:2], false); err != nil {
		t.Fatal("cancel all closed the indexer")
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.Path == paths[1] && terminal(status) })
}

func TestRemoveQueuedKeepsOtherJobs(t *testing.T) {
	fixture, paths, order := queueFixture(t, "hang")
	if err := fixture.indexer.Start(t.Context(), paths, false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	if err := fixture.indexer.RemoveQueued(strings.ToUpper(paths[1]) + string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.indexer.RemoveQueued(paths[0]); err == nil {
		t.Fatal("removed current job")
	}
	if err := fixture.indexer.RemoveQueued(paths[1]); err == nil {
		t.Fatal("removed missing job")
	}
	fixture.indexer.Cancel()
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if status.Path != paths[2] || status.State != Done || len(order) != 2 {
		t.Fatalf("remove queue = %+v", status)
	}
}

func TestInvalidBatchReportsEveryInvalidPath(t *testing.T) {
	fixture, paths, order := queueFixture(t, "happy")
	file := filepath.Join(filepath.Dir(paths[0]), "file.go")
	if err := os.WriteFile(file, []byte("package fake"), 0600); err != nil {
		t.Fatal(err)
	}
	invalid := []string{"relative", filepath.Join(paths[0], "missing"), file, filepath.VolumeName(paths[0]) + string(filepath.Separator), fixture.indexer.options.ProfilePath}
	err := fixture.indexer.Start(t.Context(), append([]string{paths[0]}, invalid...), false)
	var batch *BatchError
	if !errors.As(err, &batch) || len(batch.Reasons) != len(invalid) {
		t.Fatalf("batch reasons = %v", err)
	}
	for i, reason := range batch.Reasons {
		if reason.Path != invalid[i] || reason.Error == "" {
			t.Fatalf("reason = %+v", reason)
		}
	}
	if status := fixture.indexer.Status(); status.State != Idle || len(status.Queue) != 0 || len(order) != 0 {
		t.Fatalf("invalid batch spawned: %+v", status)
	}
}

func TestCancelDuringKnownIndexedSkipsMCPLaunch(t *testing.T) {
	fixture, paths, order := queueFixture(t, "happy")
	entered := make(chan struct{}, 1)
	fixture.indexer.options.KnownIndexed = func(ctx context.Context, _ string) (int64, bool) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return 0, false
	}
	if err := fixture.indexer.Start(t.Context(), paths[:1], false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("KnownIndexed was not called")
	}
	fixture.indexer.Cancel()
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 1 && terminal(status) })
	if status.Recent[0].State != Canceled || len(order) != 0 {
		t.Fatalf("expected cancel without MCP launch, got status=%+v spawned=%d", status.Recent[0], len(order))
	}
}

func TestForcedRebuildAndLocalSnapshotSkipKnownIndexed(t *testing.T) {
	fixture, paths, _ := queueFixture(t, "happy")
	calls := 0
	fixture.indexer.options.KnownIndexed = func(context.Context, string) (int64, bool) {
		calls++
		return 0, false
	}
	if err := fixture.indexer.Start(t.Context(), paths[:1], true); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 1 && terminal(status) })
	if calls != 0 {
		t.Fatalf("forced rebuild called KnownIndexed %d times", calls)
	}
	writeFakeSnapshot(fixture.snapshot, paths[0], snapshotEntry{Status: "indexed", Files: 3, Chunks: 9})
	if err := fixture.indexer.Start(t.Context(), paths[:1], false); err != nil {
		t.Fatal(err)
	}
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if calls != 0 || status.Recent[1].State != AlreadyIndexed || status.Recent[1].Chunks != 9 {
		t.Fatalf("local snapshot hit called KnownIndexed=%d result=%+v", calls, status.Recent[1])
	}
}

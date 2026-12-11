package indexer

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/config"
)

type repairFixture struct {
	*fixture
	paths  []string
	clock  atomic.Int64
	mu     sync.Mutex
	policy config.Client
}

func newRepairFixture(t *testing.T, scenario string) *repairFixture {
	t.Helper()
	base, paths, _ := queueFixture(t, scenario)
	fixture := &repairFixture{fixture: base, paths: paths, policy: config.CloneClient(base.settings)}
	fixture.clock.Store(time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC).UnixNano())
	fixture.indexer.options.Now = func() time.Time { return time.Unix(0, fixture.clock.Load()) }
	fixture.indexer.options.Settings = func() config.Client {
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		return config.CloneClient(fixture.policy)
	}
	fixture.update(func(settings *config.Client) { settings.IncompleteIndexes = []string{paths[0]} })
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{paths[1]: {Status: "indexed", Files: 64, Chunks: 64}})
	return fixture
}

func (fixture *repairFixture) update(change func(*config.Client)) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	change(&fixture.policy)
}

func (fixture *repairFixture) check(t *testing.T) {
	t.Helper()
	if err := fixture.indexer.CheckAutoRepair(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func writeRepairSnapshot(t *testing.T, fixture *repairFixture, entries map[string]snapshotEntry) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"formatVersion": "v2", "codebases": entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture.snapshot, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAutoRepairRequiresConnectionListenersEnabledAndIdle(t *testing.T) {
	for _, name := range []string{"offline", "milvus", "embed", "disabled", "user_active", "user_queued"} {
		t.Run(name, func(t *testing.T) {
			fixture := newRepairFixture(t, "hang")
			ready := Readiness{true, true, true}
			switch name {
			case "offline":
				ready.Online = false
			case "milvus":
				ready.Milvus = false
			case "embed":
				ready.Embed = false
			case "disabled":
				fixture.update(func(settings *config.Client) { settings.AutoRepairEnabled = false })
			case "user_active", "user_queued":
				if err := fixture.indexer.Start(t.Context(), fixture.paths[2:], false); err != nil {
					t.Fatal(err)
				}
				if name == "user_queued" {
					if err := fixture.indexer.Start(t.Context(), fixture.paths[:1], false); err != nil {
						t.Fatal(err)
					}
				}
			}
			fixture.indexer.options.Ready = func() Readiness { return ready }
			fixture.check(t)
			status := fixture.indexer.Status()
			if status.AutoRepairRemaining != 0 || status.AutoRepair || len(status.AutoRepairQueue) != 0 {
				t.Fatalf("ineligible auto jobs: %+v", status)
			}
		})
	}
}

func TestAutoRepairLocalStatesPathOrderAndOneBatch(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	missing := filepath.Join(filepath.Dir(fixture.path), "missing")
	file := filepath.Join(filepath.Dir(fixture.path), "file.txt")
	if err := os.WriteFile(file, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	fixture.update(func(settings *config.Client) {
		settings.CompletedIndexes = []config.IndexCompletion{{Path: fixture.paths[2], Files: 7, Chunks: 7}}
		settings.IncompleteIndexes = append(settings.IncompleteIndexes, missing)
	})
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{
		fixture.paths[1]: {Status: "indexed", Files: 64, Chunks: 64},
		fixture.paths[2]: {Status: "indexed", Files: 7, Chunks: 7},
		missing:          {Status: "indexed", Files: 1, Chunks: 1},
		file:             {Status: "incomplete"},
	})
	fixture.check(t)
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	if status.Path != fixture.paths[0] || !status.AutoRepair || status.AutoRepairRemaining != 2 || !reflect.DeepEqual(status.Queue, fixture.paths[1:2]) || !reflect.DeepEqual(status.AutoRepairQueue, status.Queue) {
		t.Fatalf("auto batch = %+v", status)
	}
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func() { defer workers.Done(); fixture.indexer.CheckAutoRepair(t.Context()) }()
	}
	workers.Wait()
	fixture.clock.Add(int64(20 * time.Minute))
	fixture.check(t)
	if got := fixture.indexer.Status(); got.AutoRepairRemaining != 2 || len(got.Queue) != 1 {
		t.Fatalf("overlapping repair batches: %+v", got)
	}
	fixture.indexer.mu.Lock()
	defer fixture.indexer.mu.Unlock()
	if !fixture.indexer.active.force || !fixture.indexer.pending[0].force {
		t.Fatal("repair did not force rebuilding")
	}
}

func TestUserJobsJumpAheadOfPendingAutoRepair(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.check(t)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	if err := fixture.indexer.Start(t.Context(), fixture.paths[2:], false); err != nil {
		t.Fatal(err)
	}
	status := fixture.indexer.Status()
	if !reflect.DeepEqual(status.Queue, []string{fixture.paths[2], fixture.paths[1]}) || !status.AutoRepair {
		t.Fatalf("user priority = %+v", status)
	}
	fixture.indexer.Cancel()
	status = waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 3 && terminal(status) })
	if status.Recent[1].Path != fixture.paths[2] || status.Recent[1].AutoRepair || status.Recent[2].Path != fixture.paths[1] || !status.Recent[2].AutoRepair {
		t.Fatalf("execution priority = %+v", status.Recent)
	}
}

func TestUserStartTakesOverPendingRepairAndKeepsForce(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.check(t)
	if err := fixture.indexer.Start(t.Context(), fixture.paths[1:2], false); err != nil {
		t.Fatal(err)
	}
	fixture.indexer.mu.Lock()
	defer fixture.indexer.mu.Unlock()
	if len(fixture.indexer.pending) != 1 || fixture.indexer.pending[0].autoRepair || !fixture.indexer.pending[0].force {
		t.Fatal("user request did not take over forced pending repair")
	}
}

func TestAutoRepairRechecksAfterTenMinutesWithInjectedClock(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.update(func(settings *config.Client) { settings.IncompleteIndexes = nil })
	writeRepairSnapshot(t, fixture, nil)
	fixture.check(t)
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{fixture.path: {Status: "indexed", Files: 7, Chunks: 7}})
	fixture.clock.Add(int64(10*time.Minute - time.Nanosecond))
	fixture.check(t)
	if fixture.indexer.Status().State != Idle {
		t.Fatal("repair scanned before 10 minutes")
	}
	fixture.clock.Add(1)
	fixture.check(t)
	if status := fixture.indexer.Status(); !status.AutoRepair || status.Path != fixture.path {
		t.Fatalf("10 minute check missed: %+v", status)
	}
}

func TestAutoRepairRechecksOnReadinessAndQueueDrain(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.update(func(settings *config.Client) { settings.IncompleteIndexes = nil })
	writeRepairSnapshot(t, fixture, nil)
	fixture.check(t)
	fixture.indexer.options.Ready = func() Readiness { return Readiness{} }
	fixture.check(t)
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{fixture.path: {Status: "indexed", Files: 7, Chunks: 7}})
	fixture.indexer.options.Ready = func() Readiness { return Readiness{true, true, true} }
	fixture.check(t)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	fixture.indexer.Cancel()
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{fixture.paths[1]: {Status: "indexed", Files: 8, Chunks: 8}})
	fixture.check(t)
	if status := fixture.indexer.Status(); !status.AutoRepair || status.Path != fixture.paths[1] {
		t.Fatalf("drain recheck missed: %+v", status)
	}
}

func TestAutoRepairFailureCooldownAndDoneClearsIt(t *testing.T) {
	fixture := newRepairFixture(t, "tool_error")
	writeRepairSnapshot(t, fixture, nil)
	started := fixture.indexer.options.Now()
	saved := make(chan config.AutoRepairFailure, 2)
	fixture.indexer.options.SaveAutoRepairFailure = func(failure config.AutoRepairFailure) error { saved <- failure; return nil }
	fixture.check(t)
	status := waitStatus(t, fixture.indexer, terminal)
	if status.State != Failed || !status.AutoRepair || len(saved) != 1 {
		t.Fatalf("auto failure = %+v", status)
	}
	failure := <-saved
	if failure.Path != fixture.path || !failure.RetryAfter.Equal(started.Add(24*time.Hour)) || failure.LastError == "" || strings.Contains(failure.LastError, fixture.settings.Milvus.Password) {
		t.Fatalf("cooldown = %+v", failure)
	}
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || !rows[0].Incomplete || rows[0].Recovered || rows[0].LastError != failure.LastError || rows[0].RepairAfter == "" {
		t.Fatalf("cooldown row = %+v", rows)
	}
	fixture.check(t)
	fixture.clock.Add(int64(24*time.Hour - time.Nanosecond))
	fixture.check(t)
	if len(fixture.indexer.Status().Recent) != 1 {
		t.Fatal("cooldown path was automatically queued")
	}
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		return fixtureCommand(environment, "force", fixture.snapshot, fixture.path)
	}
	fixture.clock.Add(1)
	fixture.check(t)
	status = waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if status.State != Done {
		t.Fatalf("cooldown retry = %+v", status)
	}
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{fixture.path: {Status: "indexed", Files: 24, Chunks: 24}})
	rows = fixture.indexer.LocalCodebases()
	if len(rows) != 1 || rows[0].Incomplete || rows[0].Recovered || !rows[0].CompletedHere || rows[0].LastError != "" || rows[0].RepairAfter != "" {
		t.Fatalf("done did not clear cooldown/provenance: %+v", rows)
	}
}

func TestPersistedAutoRepairCooldownSurvivesRestart(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	writeRepairSnapshot(t, fixture, nil)
	fixture.update(func(settings *config.Client) {
		settings.IncompleteIndexes = nil
		settings.AutoRepairFailures = []config.AutoRepairFailure{{Path: fixture.path, RetryAfter: fixture.indexer.options.Now().Add(24 * time.Hour), LastError: "fake previous failure"}}
	})
	fixture.check(t)
	if fixture.indexer.Status().State != Idle {
		t.Fatal("persisted cooldown requeued")
	}
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || !rows[0].Incomplete || rows[0].LastError != "fake previous failure" {
		t.Fatalf("persisted failure lost: %+v", rows)
	}
}

func TestPauseHoldsAutoJobsButUserJobsContinue(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.check(t)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	fixture.indexer.SetAutoRepairPaused(true)
	if err := fixture.indexer.Start(t.Context(), fixture.paths[2:], false); err != nil {
		t.Fatal(err)
	}
	if status := fixture.indexer.Status(); !status.AutoRepair || !status.AutoRepairPaused {
		t.Fatal("pause canceled running auto job")
	}
	fixture.indexer.Cancel()
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if status.Path != fixture.paths[2] || len(status.Queue) != 1 || !status.AutoRepairPaused {
		t.Fatalf("pause blocked user or ran auto: %+v", status)
	}
	fixture.clock.Add(int64(11 * time.Minute))
	fixture.check(t)
	if fixture.indexer.Status().AutoRepairRemaining != 1 {
		t.Fatal("pause enqueued another batch")
	}
	fixture.indexer.SetAutoRepairPaused(false)
	fixture.check(t)
	status = waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 3 && terminal(status) })
	if status.Path != fixture.paths[1] || !status.AutoRepair {
		t.Fatalf("resume missed pending auto: %+v", status)
	}
}

func TestCancelAutoRepairOnlyPreservesUserJobs(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		return fixtureCommand(environment, "hang", fixture.snapshot, fixture.indexer.Status().Path)
	}
	fixture.check(t)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	if err := fixture.indexer.Start(t.Context(), fixture.paths[2:], false); err != nil {
		t.Fatal(err)
	}
	fixture.indexer.CancelAutoRepair()
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return status.Path == fixture.paths[2] && status.State == Indexing })
	if status.AutoRepair || !status.AutoRepairPaused || len(status.Queue) != 0 || status.AutoRepairRemaining != 0 {
		t.Fatalf("cancel-auto affected user: %+v", status)
	}
	fixture.indexer.CancelAutoRepair()
	if status := fixture.indexer.Status(); status.State != Indexing {
		t.Fatal("cancel-auto canceled running user job")
	}
	fixture.check(t)
	for _, result := range status.Recent {
		if !result.AutoRepair || result.State != Canceled {
			t.Fatalf("cancel-auto result = %+v", result)
		}
	}
}

func TestSettingOffRemovesPendingAutoAndLetsRunningFinish(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.check(t)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	fixture.update(func(settings *config.Client) { settings.AutoRepairEnabled = false })
	fixture.check(t)
	status := fixture.indexer.Status()
	if status.State != Indexing || !status.AutoRepair || len(status.Queue) != 0 || status.AutoRepairEnabled {
		t.Fatalf("disable policy = %+v", status)
	}
}

func TestPickerAddForcesIncompleteAndRecoveredWithoutForceToggle(t *testing.T) {
	for _, state := range []string{"incomplete", "recovered", "failed"} {
		t.Run(state, func(t *testing.T) {
			fixture := newFixture(t, "force")
			entry := snapshotEntry{Status: "indexed", Files: 64, Chunks: 64}
			switch state {
			case "incomplete":
				entry.Status = "incomplete"
			case "failed":
				entry = snapshotEntry{Status: "indexfailed", ErrorMessage: "UNAVAILABLE: No connection established"}
			}
			writeFakeSnapshot(fixture.snapshot, fixture.path, entry)
			fixture.start(t, false)
			if status := waitStatus(t, fixture.indexer, terminal); status.State != Done || status.AutoRepair {
				t.Fatalf("picker add skipped suspicious index: %+v", status)
			}
		})
	}
}

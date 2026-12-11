package indexer

import (
	"reflect"
	"slices"
	"testing"

	"icontext/internal/config"
)

func TestUpdateHoldDropsRepairsPreservesUserQueueAndFinishesRunningJob(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.check(t)
	// Wait for the fixture snapshot before replacing it with completion.
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing && status.Percent > 0 })
	if err := fixture.indexer.Start(t.Context(), fixture.paths[2:], false); err != nil {
		t.Fatal(err)
	}
	fixture.indexer.HoldForUpdate(true)
	status := fixture.indexer.Status()
	if !status.AutoRepair || status.AutoRepairPaused || !reflect.DeepEqual(status.Queue, fixture.paths[2:]) || len(status.AutoRepairQueue) != 0 {
		t.Fatalf("update hold = %+v", status)
	}
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 4, Chunks: 12, Updated: "complete"})
	status = waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if status.Path != fixture.paths[2] || status.Recent[0].State != Done || status.Recent[0].Path != fixture.path || len(status.Queue) != 0 {
		t.Fatalf("running/user jobs did not finish: %+v", status)
	}
	fixture.check(t)
	if len(fixture.indexer.Status().Recent) != 2 {
		t.Fatal("repair started during update hold")
	}
	writeRepairSnapshot(t, fixture, map[string]snapshotEntry{fixture.paths[1]: {Status: "indexed", Files: 64, Chunks: 64}})
	restarted := New(fixture.indexer.options)
	t.Cleanup(restarted.Close)
	if err := restarted.CheckAutoRepair(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status := restarted.Status(); !status.AutoRepair || status.Path != fixture.paths[1] && !slices.Contains(status.AutoRepairQueue, fixture.paths[1]) {
		t.Fatalf("restart did not rediscover dropped repair: %+v", status)
	}
}

func TestRepairSettingsCannotBypassUpdateHold(t *testing.T) {
	fixture := newRepairFixture(t, "hang")
	fixture.indexer.HoldForUpdate(true)
	fixture.indexer.SetAutoRepairPaused(false)
	fixture.update(func(settings *config.Client) { settings.AutoRepairEnabled = false })
	fixture.check(t)
	fixture.update(func(settings *config.Client) { settings.AutoRepairEnabled = true })
	fixture.check(t)
	if status := fixture.indexer.Status(); status.State != Idle || status.AutoRepairRemaining != 0 {
		t.Fatalf("repair bypassed update hold: %+v", status)
	}
	fixture.indexer.HoldForUpdate(false)
	fixture.check(t)
	if !fixture.indexer.Status().AutoRepair {
		t.Fatal("releasing update hold did not reschedule repairs")
	}
}

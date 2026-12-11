package main

import (
	"context"
	"testing"
	"time"

	"icontext/internal/indexer"
)

func TestAutoRepairSettingsAndControlBindings(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	calls := 0
	manager := &fakeIndexer{repairCheck: func(ctx context.Context) error {
		calls++
		if ctx != service.ctx {
			t.Error("repair lost service lifetime")
		}
		return nil
	}}
	service.options.indexer = manager
	view := service.Settings().Settings
	if !view.AutoRepairEnabled {
		t.Fatal("repair switch must default on")
	}
	view.AutoRepairEnabled = false
	if result := service.SaveSettings(view); !result.OK || core.Settings().AutoRepairEnabled || calls != 1 {
		t.Fatalf("repair setting was not applied: %+v calls=%d", result, calls)
	}
	if result := service.SetAutoRepairPaused(true); !result.OK || !manager.repairPaused {
		t.Fatal("pause did not reach queue")
	}
	if result := service.SetAutoRepairPaused(false); !result.OK || manager.repairPaused {
		t.Fatal("resume did not reach queue")
	}
	if result := service.CancelAutoRepair(); !result.OK || !manager.repairCanceled || manager.canceledAll || manager.canceled {
		t.Fatal("auto-only cancellation used general cancellation")
	}
	service.options.indexer = nil
	for _, result := range []ActionResult{service.SetAutoRepairPaused(true), service.CancelAutoRepair()} {
		if result.OK || result.Error == "" {
			t.Fatal("missing repair service reported success")
		}
	}
}

func TestAutoRepairCheckUsesActionLockAndCanceledContext(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	calls := make(chan struct{}, 2)
	service.options.indexer = &fakeIndexer{repairCheck: func(context.Context) error { calls <- struct{}{}; return nil }}
	service.actions.Lock()
	entered, finished := make(chan struct{}), make(chan struct{})
	go func() { close(entered); service.refreshAutoRepair(t.Context()); close(finished) }()
	<-entered
	select {
	case <-calls:
		service.actions.Unlock()
		t.Fatal("automatic repair bypassed MCP action exclusion")
	case <-time.After(20 * time.Millisecond):
	}
	service.actions.Unlock()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("repair check stayed locked")
	}
	<-calls
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	service.refreshAutoRepair(ctx)
	if len(calls) != 0 {
		t.Fatal("shutdown allowed new repair work")
	}
}

func TestAutoRepairPendingJobsBlockExplicitMCP(t *testing.T) {
	service, _, _, _, _ := fakeClientService()
	service.options.indexer = &fakeIndexer{status: indexer.Status{State: indexer.Done, AutoRepairPaused: true, AutoRepairQueue: []string{"fake"}, Queue: []string{"fake"}}}
	if service.mcpJobGuard() == nil {
		t.Fatal("paused auto queue allowed explicit MCP restart")
	}
}

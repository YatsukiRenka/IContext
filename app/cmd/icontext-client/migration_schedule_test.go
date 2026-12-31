package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
}

func (clock *fakeClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *fakeClock) Advance(d time.Duration) {
	clock.mu.Lock()
	clock.now = clock.now.Add(d)
	clock.mu.Unlock()
}

type threadSafeMigration struct {
	mu        sync.Mutex
	portCalls int
	lastPorts []int
	owners    []portOwner
	portErr   error
	portHook  func(context.Context, []int) ([]portOwner, error)
	inspected chan struct{}
}

func newThreadSafeMigration() *threadSafeMigration {
	return &threadSafeMigration{inspected: make(chan struct{}, 32)}
}

func (system *threadSafeMigration) PortOwners(ctx context.Context, ports []int) ([]portOwner, error) {
	system.mu.Lock()
	system.portCalls++
	system.lastPorts = append([]int(nil), ports...)
	hook := system.portHook
	owners := append([]portOwner(nil), system.owners...)
	err := system.portErr
	system.mu.Unlock()
	if hook != nil {
		owners, err = hook(ctx, ports)
	}
	select {
	case system.inspected <- struct{}{}:
	default:
	}
	return owners, err
}

func (system *threadSafeMigration) calls() (ports int, lastPorts []int) {
	system.mu.Lock()
	defer system.mu.Unlock()
	return system.portCalls, append([]int(nil), system.lastPorts...)
}

type spyCore struct {
	*fakeCore
	settingsCalls atomic.Int32
}

func (core *spyCore) Settings() config.Client {
	core.settingsCalls.Add(1)
	return core.fakeCore.Settings()
}

func newScheduledService(t *testing.T) (*ClientService, *spyCore, *threadSafeMigration, *fakeClock) {
	t.Helper()
	service, core, _, _, _ := fakeClientService()
	spy := &spyCore{fakeCore: core}
	migration := newThreadSafeMigration()
	clock := newFakeClock()
	service.options.core = spy
	service.options.migration = migration
	service.options.now = clock.Now
	return service, spy, migration, clock
}

func TestMigrationStartupRunsOnceOnSuccessAndFailure(t *testing.T) {
	for _, startErr := range []error{nil, errors.New("fake start error")} {
		name := "success"
		if startErr != nil {
			name = "failure"
		}
		t.Run(name, func(t *testing.T) {
			service, core, migration, _ := newScheduledService(t)
			core.status.Running = false
			core.startErr = startErr
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			service.start(ctx)
			defer service.stop()
			waitMigrationSignal(t, migration.inspected)
			time.Sleep(30 * time.Millisecond)
			ports, _ := migration.calls()
			if ports != 1 {
				t.Fatalf("initial inspection count: ports=%d; want 1", ports)
			}
		})
	}
}

func TestTrayAnd24HourIdleDoNotTriggerMigration(t *testing.T) {
	service, core, migration, clock := newScheduledService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.start(ctx)
	defer service.stop()
	waitMigrationPublishedAt(t, service, clock.Now())

	beforeSettings := core.settingsCalls.Load()
	for range 24 {
		clock.Advance(time.Hour)
		tray := service.trayStatus()
		if tray.tray != "ok" || tray.path != "lan" {
			t.Fatalf("unexpected tray snapshot: %+v", tray)
		}
	}
	if core.settingsCalls.Load() != beforeSettings {
		t.Fatal("trayStatus called Settings()")
	}
	time.Sleep(30 * time.Millisecond)
	ports, _ := migration.calls()
	if ports != 1 {
		t.Fatalf("idle 24h with tray triggered extra inspections: ports=%d", ports)
	}
}

func TestMigrationCooldownCoalescingAndNonBlockingViews(t *testing.T) {
	service, _, migration, clock := newScheduledService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.start(ctx)
	defer service.stop()
	waitMigrationPublishedAt(t, service, clock.Now())

	// Inside 5-minute clean cooldown: repeated Status/Settings trigger nothing.
	clock.Advance(4*time.Minute + 59*time.Second)
	_ = service.Status()
	_ = service.Settings()
	time.Sleep(30 * time.Millisecond)
	if ports, _ := migration.calls(); ports != 1 {
		t.Fatalf("clean cooldown breached: ports=%d", ports)
	}

	// Block the next inspection and verify concurrent demands coalesce and views return immediately.
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	migration.mu.Lock()
	migration.portHook = func(ctx context.Context, _ []int) ([]portOwner, error) {
		close(entered)
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	migration.mu.Unlock()

	clock.Advance(time.Second)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(2)
		go func() { defer wg.Done(); _ = service.Status() }()
		go func() { defer wg.Done(); _ = service.Settings() }()
	}
	waitMigrationSignal(t, entered)
	doneViews := make(chan struct{})
	go func() { wg.Wait(); close(doneViews) }()
	waitMigrationSignal(t, doneViews)
	releaseOnce.Do(func() { close(release) })
	waitMigrationPublishedAt(t, service, clock.Now())
	time.Sleep(30 * time.Millisecond)
	if ports, _ := migration.calls(); ports != 2 {
		t.Fatalf("concurrent post-cooldown requests did not coalesce: ports=%d; want 2", ports)
	}
}

func TestMigrationProblemCooldownIs60Seconds(t *testing.T) {
	service, core, migration, clock := newScheduledService(t)
	migration.portErr = errors.New("ports failed " + core.settings.Milvus.Password)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.start(ctx)
	defer service.stop()
	waitMigrationPublishedAt(t, service, clock.Now())
	waitForCondition(t, func() bool { return service.Status().Migration.LastError != "" })

	status := service.Status()
	if !strings.Contains(status.Migration.LastError, "ports failed") {
		t.Fatalf("missing port error: %+v", status.Migration)
	}
	assertNoSecrets(t, status, core.settings)

	clock.Advance(59 * time.Second)
	_ = service.Status()
	time.Sleep(30 * time.Millisecond)
	if ports, _ := migration.calls(); ports != 1 {
		t.Fatalf("problem cooldown breached at 59s: ports=%d", ports)
	}
	clock.Advance(time.Second)
	_ = service.Status()
	waitMigrationPublishedAt(t, service, clock.Now())
	if ports, _ := migration.calls(); ports != 2 {
		t.Fatalf("problem cooldown did not retry at 60s: ports=%d", ports)
	}
}

func TestMigrationForcedRefreshOnImportSaveAndBindRollback(t *testing.T) {
	service, core, migration, _ := newScheduledService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.start(ctx)
	defer service.stop()
	waitMigrationSignal(t, migration.inspected)

	// ImportPairing forces inspection even inside clean cooldown.
	if result := service.ImportPairing(); !result.OK {
		t.Fatalf("ImportPairing failed: %+v", result)
	}
	if ports, _ := migration.calls(); ports != 2 {
		t.Fatalf("ImportPairing did not force inspection: ports=%d", ports)
	}

	// SaveSettings with bind failure on attempted port 18081 diagnoses attempted port
	// while excluding it from cached conflicts of restored port 8081.
	migration.mu.Lock()
	migration.owners = []portOwner{{Address: "127.0.0.1:18081", Port: 18081, PID: 777}}
	migration.mu.Unlock()
	core.updateErr = &clientapp.ListenerBindError{Target: "embed", Port: 18081, Err: errors.New("address already in use")}
	view := settingsView(core.Settings())
	view.EmbeddingPort = 18081
	result := service.SaveSettings(view)
	if result.OK || !strings.Contains(result.Error, "process 777") || !strings.Contains(result.Error, "18081") {
		t.Fatalf("bind error lacked owner PID: %+v", result)
	}
	_, lastPorts := migration.calls()
	foundAttempted := false
	for _, port := range lastPorts {
		if port == 18081 {
			foundAttempted = true
		}
	}
	if !foundAttempted {
		t.Fatalf("attempted port 18081 was not inspected: %v", lastPorts)
	}
	status := service.Status()
	if len(status.Migration.Conflicts) != 0 {
		t.Fatalf("rolled-back port leaked into cached conflicts: %+v", status.Migration.Conflicts)
	}
	// listenerError must match both target and port.
	msg := listenerError(ListenerView{Target: "embed", Enabled: true}, 8081, MigrationStatus{
		Conflicts: []PortConflict{{Target: "embed", Port: 18081, PID: 777}},
	})
	if msg != "" {
		t.Fatalf("mismatched port attached conflict error: %q", msg)
	}
	core.updateErr = nil
	if result := service.SaveSettings(settingsView(core.Settings())); !result.OK {
		t.Fatalf("SaveSettings failed: %+v", result)
	}
	if ports, _ := migration.calls(); ports != 4 {
		t.Fatalf("SaveSettings did not force inspection: ports=%d", ports)
	}
}

func TestShutdownCancelsBlockedMigrationInspection(t *testing.T) {
	service, _, migration, _ := newScheduledService(t)
	entered := make(chan struct{})
	canceled := make(chan struct{})
	migration.portHook = func(ctx context.Context, _ []int) ([]portOwner, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.start(ctx)
	waitMigrationSignal(t, entered)
	done := make(chan struct{})
	go func() {
		service.stop()
		close(done)
	}()
	waitMigrationSignal(t, canceled)
	waitMigrationSignal(t, done)
}

func waitMigrationSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for migration signal")
	}
}

func waitMigrationPublishedAt(t *testing.T, service *ClientService, want time.Time) {
	t.Helper()
	waitForCondition(t, func() bool {
		service.mu.Lock()
		defer service.mu.Unlock()
		return service.migration.Checked && service.migrationCheckedAt.Equal(want)
	})
}

func waitForCondition(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !check() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !check() {
		t.Fatal("condition did not become true before timeout")
	}
}

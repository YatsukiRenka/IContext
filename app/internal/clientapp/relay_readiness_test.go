package clientapp

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/relay"
)

func TestListenerBindErrorIdentityAndRollback(t *testing.T) {
	app, _, _, _ := settingsFixture(t)
	underlying := errors.New("address already in use")
	listen := app.options.Listen
	app.options.Listen = func(network, address string) (net.Listener, error) {
		if address == "127.0.0.1:18081" {
			return nil, underlying
		}
		return listen(network, address)
	}
	next := app.Settings()
	next.Listeners["embed"] = config.Listener{Port: 18081, Enabled: true}
	err := app.UpdateSettings(next)
	var bindErr *ListenerBindError
	if !errors.As(err, &bindErr) {
		t.Fatalf("expected ListenerBindError, got %v", err)
	}
	if bindErr.Target != "embed" || bindErr.Port != 18081 || !errors.Is(err, underlying) {
		t.Fatalf("unexpected bind error: %+v", bindErr)
	}
	if bindErr.Error() != "clientapp: listen embed on port 18081: address already in use" {
		t.Fatalf("unexpected message: %q", bindErr.Error())
	}
}

func TestRelayReadinessDebouncesDuplicatesAndCancelsOnLogout(t *testing.T) {
	run, network := newMonitorTestRuntime(t, 40*time.Millisecond)
	defer close(network.changes)
	listener := run.relayStatusListener()

	ready := relay.Status{Running: true, LoginKnown: true, LoggedIn: true}
	notReady := relay.Status{Running: true, LoginKnown: true, LoggedIn: false}

	// Duplicate ready notifications yield one delayed path notification.
	listener(ready)
	time.Sleep(15 * time.Millisecond)
	listener(ready)
	waitNotify(t, run.changes, 200*time.Millisecond)
	expectNoNotify(t, run.changes, 80*time.Millisecond)

	// Logout before delay expires cancels the pending notification.
	listener(notReady)
	listener(ready)
	time.Sleep(15 * time.Millisecond)
	listener(notReady)
	expectNoNotify(t, run.changes, 80*time.Millisecond)

	// Logout followed by login schedules a new notification.
	listener(ready)
	waitNotify(t, run.changes, 200*time.Millisecond)
}

func TestRelayReadinessLogoutReloginDoesNotFireStaleTimerEarly(t *testing.T) {
	state := newRelayReadiness()
	ready := relay.Status{Running: true, LoginKnown: true, LoggedIn: true}
	notReady := relay.Status{Running: true, LoginKnown: true, LoggedIn: false}

	state.observe(ready)
	ok, triggered, staleGen := state.consume()
	if !ok || !triggered || !state.isReadyFor(staleGen) {
		t.Fatalf("initial consume = ok:%t triggered:%t gen:%d", ok, triggered, staleGen)
	}
	state.observe(notReady)
	state.observe(ready)
	if state.isReadyFor(staleGen) {
		t.Fatal("stale generation remained valid after logout and re-login")
	}

	run, network := newMonitorTestRuntime(t, 60*time.Millisecond)
	defer close(network.changes)
	listener := run.relayStatusListener()
	listener(ready)
	time.Sleep(45 * time.Millisecond)
	listener(notReady)
	listener(ready)
	// Old timer would fire at ~15ms from now; guard must hold until the new 60ms delay completes.
	expectNoNotify(t, run.changes, 30*time.Millisecond)
	waitNotify(t, run.changes, 200*time.Millisecond)
}

func TestRelayReadinessRetainsStartupLoginAndForwardsNetworkChanges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	network := &networkTestSource{changes: make(chan struct{}, 2)}
	run := &runtime{
		ctx: ctx, cancel: cancel, relayReady: newRelayReadiness(),
		relayReadyDelay: 30 * time.Millisecond, changes: make(chan struct{}, 4),
		network: network, events: applog.NewRecorder(nil),
	}
	listener := run.relayStatusListener()
	// Login occurs before monitor starts.
	listener(relay.Status{Running: true, LoginKnown: true, LoggedIn: true})
	run.workers.Add(1)
	go run.monitor()
	defer func() { cancel(); run.workers.Wait() }()

	waitNotify(t, run.changes, 200*time.Millisecond)

	// Network change forwards and closing the source does not busy-loop or kill relay events.
	network.changes <- struct{}{}
	waitNotify(t, run.changes, 200*time.Millisecond)
	close(network.changes)
	expectNoNotify(t, run.changes, 60*time.Millisecond)

	listener(relay.Status{Running: true, LoginKnown: true, LoggedIn: false})
	listener(relay.Status{Running: true, LoginKnown: true, LoggedIn: true})
	waitNotify(t, run.changes, 200*time.Millisecond)
}

func TestRelayStatusListenerDoesNotAcquireRunMutex(t *testing.T) {
	run := &runtime{
		relayReady: newRelayReadiness(),
		events:     applog.NewRecorder(nil),
	}
	listener := run.relayStatusListener()
	run.mu.Lock()
	done := make(chan struct{})
	go func() {
		listener(relay.Status{Running: true, LoginKnown: true, LoggedIn: true})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		run.mu.Unlock()
		t.Fatal("relay status listener blocked on run.mu")
	}
	run.mu.Unlock()
}

type networkTestSource struct{ changes chan struct{} }

func (source *networkTestSource) Changes() <-chan struct{} { return source.changes }
func (*networkTestSource) Close() error                    { return nil }

func newMonitorTestRuntime(t *testing.T, delay time.Duration) (*runtime, *networkTestSource) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	network := &networkTestSource{changes: make(chan struct{}, 2)}
	run := &runtime{
		ctx: ctx, cancel: cancel, relayReady: newRelayReadiness(),
		relayReadyDelay: delay, changes: make(chan struct{}, 4),
		network: network, events: applog.NewRecorder(nil),
	}
	run.workers.Add(1)
	go run.monitor()
	t.Cleanup(func() {
		cancel()
		run.workers.Wait()
	})
	return run, network
}

func waitNotify(t *testing.T, ch <-chan struct{}, timeout time.Duration) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatal("expected path notification")
	}
}

func expectNoNotify(t *testing.T, ch <-chan struct{}, duration time.Duration) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected path notification")
	case <-time.After(duration):
	}
}

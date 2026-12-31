package gui

import (
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeTimer struct {
	clock    *fakeClock
	deadline time.Time
	fn       func()
	stopped  bool
}

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped {
		return false
	}
	t.stopped = true
	return true
}

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) afterFunc(d time.Duration, fn func()) shellTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &fakeTimer{clock: c, deadline: c.now.Add(d), fn: fn}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *fakeClock) activeTimers() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, timer := range c.timers {
		if !timer.stopped {
			count++
		}
	}
	return count
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	c.now = target
	var due []*fakeTimer
	for _, timer := range c.timers {
		if !timer.stopped && !timer.deadline.After(target) {
			timer.stopped = true
			due = append(due, timer)
		}
	}
	c.mu.Unlock()
	for _, timer := range due {
		timer.fn()
	}
}

type lifecycleFixture struct {
	shell   *Shell
	clock   *fakeClock
	mu      sync.Mutex
	nextID  uint
	windows map[uint]*fakeWindow
	created []*fakeWindow
	opts    []application.WebviewWindowOptions
	diags   []string
	themes  []config.Theme
	quits   int
	queued  []func()
	async   bool
	makeWin func(application.WebviewWindowOptions, uint) (*fakeWindow, bool)
}

func newLifecycleFixture(options Options) *lifecycleFixture {
	f := &lifecycleFixture{
		clock:   newFakeClock(),
		windows: make(map[uint]*fakeWindow),
	}
	store := options.ThemeStore
	if store == nil {
		store = &memoryThemeStore{theme: config.ThemeLight}
	}
	themes := newThemeService(store)
	s := &Shell{
		options:                options,
		icons:                  DefaultTrayIcons(),
		tray:                   &fakeTray{},
		themes:                 themes,
		gracePeriod:            effectiveGracePeriod(options.GracePeriod),
		removalInterval:        10 * time.Millisecond,
		removalWarnAfter:       5 * time.Second,
		removalBackoffInterval: 250 * time.Millisecond,
		afterFunc:              f.clock.afterFunc,
		now:                    f.clock.Now,
	}
	s.dispatch = func(fn func()) {
		if f.async {
			f.mu.Lock()
			f.queued = append(f.queued, fn)
			f.mu.Unlock()
			return
		}
		fn()
	}
	s.createWindow = func(opts application.WebviewWindowOptions) shellWindow {
		f.mu.Lock()
		f.nextID++
		id := f.nextID
		f.opts = append(f.opts, opts)
		makeFn := f.makeWin
		f.mu.Unlock()
		var win *fakeWindow
		register := true
		if makeFn != nil {
			win, register = makeFn(opts, id)
		} else {
			win = &fakeWindow{id: id, visible: !opts.Hidden, hwnd: unsafe.Pointer(new(byte))}
		}
		if win == nil {
			return nil
		}
		f.mu.Lock()
		f.created = append(f.created, win)
		if register {
			f.windows[win.id] = win
		}
		f.mu.Unlock()
		return win
	}
	s.windowExists = func(id uint) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		_, ok := f.windows[id]
		return ok
	}
	s.validateNative = func(w shellWindow) bool {
		return w != nil && w.NativeWindow() != nil
	}
	s.applyTheme = func(w shellWindow, theme config.Theme, _ bool) {
		f.mu.Lock()
		f.themes = append(f.themes, theme)
		f.mu.Unlock()
	}
	s.quitApp = func() {
		f.mu.Lock()
		f.quits++
		f.mu.Unlock()
	}
	s.logDiag = func(msg string) {
		f.mu.Lock()
		f.diags = append(f.diags, msg)
		f.mu.Unlock()
	}
	themes.apply = s.applyThemeToCurrent
	f.shell = s
	return f
}

func (f *lifecycleFixture) flush() {
	for {
		f.mu.Lock()
		if len(f.queued) == 0 {
			f.mu.Unlock()
			return
		}
		batch := f.queued
		f.queued = nil
		f.mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

func (f *lifecycleFixture) removeWindow(id uint) {
	f.mu.Lock()
	delete(f.windows, id)
	f.mu.Unlock()
}

func (f *lifecycleFixture) closeUser(id uint) bool {
	event := application.NewWindowEvent()
	f.shell.onWindowClosing(id, event)
	return event.IsCancelled()
}

func TestStartupModesAndPreStartupActivation(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv", StartHidden: true})
	f.shell.onApplicationStarted()
	if len(f.created) != 0 || f.shell.Visible() {
		t.Fatalf("minimized startup created window: count=%d visible=%t", len(f.created), f.shell.Visible())
	}

	fg := newLifecycleFixture(Options{Name: "srv", StartHidden: false})
	fg.shell.onApplicationStarted()
	if len(fg.created) != 1 || fg.opts[0].Hidden || fg.opts[0].URL != "/" || !fg.shell.Visible() {
		t.Fatalf("foreground startup wrong: opts=%+v visible=%t", fg.opts, fg.shell.Visible())
	}

	pre := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	pre.shell.Show()
	pre.shell.Show()
	if len(pre.created) != 0 {
		t.Fatal("window created before ApplicationStarted")
	}
	pre.shell.onApplicationStarted()
	if len(pre.created) != 1 || pre.opts[0].Hidden || pre.opts[0].URL != "/" || !pre.shell.Visible() {
		t.Fatalf("pre-startup Show did not override probe: opts=%+v", pre.opts)
	}
	pre.shell.ReclaimHiddenProbe()
	if !pre.shell.Visible() {
		t.Fatal("reclaim destroyed a window claimed before startup")
	}

	probe := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	probe.shell.onApplicationStarted()
	if len(probe.created) != 1 || !probe.opts[0].Hidden || probe.opts[0].URL != "/?probe=1" || probe.shell.Visible() {
		t.Fatalf("probe startup wrong: opts=%+v visible=%t", probe.opts, probe.shell.Visible())
	}
	if probe.clock.activeTimers() != 0 {
		t.Fatal("hidden probe must not arm a grace timer")
	}
}

func TestConcurrentShowDuringCreationCoalesces(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "cli", StartHidden: true})
	f.async = true
	f.shell.onApplicationStarted()
	f.shell.Show()
	f.shell.Show()
	if len(f.created) != 0 {
		t.Fatal("creation bypassed dispatch")
	}
	f.flush()
	if len(f.created) != 1 || !f.shell.Visible() {
		t.Fatalf("coalesced creation = %d visible=%t", len(f.created), f.shell.Visible())
	}
}

func TestGraceRetentionReclaimAndWarmReopen(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv", GracePeriod: 0})
	if f.shell.gracePeriod != 15*time.Second {
		t.Fatalf("default grace = %s, want 15s", f.shell.gracePeriod)
	}
	neg := newLifecycleFixture(Options{Name: "srv", GracePeriod: -2 * time.Second})
	if neg.shell.gracePeriod != 15*time.Second {
		t.Fatalf("negative grace = %s, want 15s", neg.shell.gracePeriod)
	}

	f.shell.onApplicationStarted()
	win := f.created[0]
	f.shell.onWindowRuntimeReady(win.id)
	if !f.closeUser(win.id) {
		t.Fatal("user close must cancel synchronously")
	}
	if f.shell.Visible() || f.clock.activeTimers() != 1 {
		t.Fatalf("after close: visible=%t timers=%d", f.shell.Visible(), f.clock.activeTimers())
	}
	if win.js[len(win.js)-1] != visibilityHiddenJS {
		t.Fatalf("hide JS = %q", win.js[len(win.js)-1])
	}
	// Duplicate close while hidden must not arm another timer.
	if !f.closeUser(win.id) || f.clock.activeTimers() != 1 {
		t.Fatal("duplicate close while hidden armed extra timer")
	}
	f.clock.advance(14999 * time.Millisecond)
	if len(f.created) != 1 || countCall(win.calls, "close") != 0 {
		t.Fatal("window reclaimed before 15s grace expired")
	}
	// Reopen before grace expiry keeps the same window and cancels timer.
	f.shell.Show()
	if !f.shell.Visible() || f.clock.activeTimers() != 0 {
		t.Fatal("warm reopen did not cancel grace timer")
	}
	if win.js[len(win.js)-1] != visibilityVisibleJS {
		t.Fatalf("restore JS = %q", win.js[len(win.js)-1])
	}
	// Close -> reopen -> close: only latest timer reclaims.
	f.closeUser(win.id)
	f.clock.advance(10 * time.Second)
	f.shell.Show()
	f.closeUser(win.id)
	f.clock.advance(6 * time.Second)
	if countCall(win.calls, "close") != 0 {
		t.Fatal("old grace timer reclaimed after reopen")
	}
	f.clock.advance(9 * time.Second)
	if countCall(win.calls, "close") != 1 {
		t.Fatalf("latest grace timer close count = %d, want 1", countCall(win.calls, "close"))
	}
	// Real close event during closing must pass through without cancellation.
	if f.closeUser(win.id) {
		t.Fatal("real close event was cancelled in closing state")
	}
}

func TestQueuedGraceExpiryAfterReopenIsNoOp(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv"})
	f.shell.onApplicationStarted()
	win := f.created[0]
	f.closeUser(win.id)
	f.async = true
	f.clock.advance(15 * time.Second)
	f.shell.Show()
	f.flush()
	if countCall(win.calls, "close") != 0 || !f.shell.Visible() {
		t.Fatalf("queued stale expiry closed reopened window: calls=%v visible=%t", win.calls, f.shell.Visible())
	}
}

func TestActivationDuringClosingWaitsForRemovalAndBacksOff(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv"})
	f.shell.onApplicationStarted()
	first := f.created[0]
	f.closeUser(first.id)
	f.clock.advance(15 * time.Second)
	f.shell.Show()
	if len(f.created) != 1 {
		t.Fatal("replacement created before manager removal")
	}
	f.clock.advance(5 * time.Second)
	if len(f.diags) != 1 || !strings.Contains(f.diags[0], "removal still pending") {
		t.Fatalf("expected removal diagnostic after 5s, got %v", f.diags)
	}
	f.removeWindow(first.id)
	f.shell.Show()
	if len(f.created) != 2 || !f.shell.Visible() || f.opts[1].URL != "/" {
		t.Fatalf("backed-off activation did not create fresh window: count=%d visible=%t", len(f.created), f.shell.Visible())
	}
	// Late callbacks from previous generation are ignored.
	f.shell.onWindowRuntimeReady(first.id)
	if !f.closeUser(first.id) && !f.shell.Visible() {
		t.Fatal("late close from old window affected replacement")
	}
}

func TestFailedCreationResetsAndAllowsLaterRetry(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv"})
	step := 0
	f.makeWin = func(opts application.WebviewWindowOptions, id uint) (*fakeWindow, bool) {
		step++
		switch step {
		case 1:
			return nil, false
		case 2:
			return &fakeWindow{id: id, hwnd: unsafe.Pointer(new(byte))}, false // missing from manager
		case 3:
			return &fakeWindow{id: id, hwnd: nil}, true // registered but nil native window
		default:
			return &fakeWindow{id: id, hwnd: unsafe.Pointer(new(byte))}, true
		}
	}
	f.shell.onApplicationStarted()
	if f.shell.Visible() || len(f.diags) != 1 || step != 1 {
		t.Fatalf("nil failure wrong: visible=%t diags=%v step=%d", f.shell.Visible(), f.diags, step)
	}
	f.shell.Show()
	if f.shell.Visible() || len(f.diags) != 2 || step != 2 {
		t.Fatalf("unregistered failure wrong: visible=%t diags=%v step=%d", f.shell.Visible(), f.diags, step)
	}
	f.shell.Show()
	unusable := f.created[len(f.created)-1]
	if f.shell.Visible() || countCall(unusable.calls, "close") != 1 {
		t.Fatalf("nil native window was not cleaned up: calls=%v", unusable.calls)
	}
	f.removeWindow(unusable.id)
	f.clock.advance(10 * time.Millisecond)
	f.shell.Show()
	if !f.shell.Visible() || len(f.diags) != 3 {
		t.Fatalf("retry after failure did not succeed: visible=%t diags=%v", f.shell.Visible(), f.diags)
	}
}

func TestProbeReclamationRaces(t *testing.T) {
	// Immediate reclaim while hidden.
	f := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	f.shell.onApplicationStarted()
	probe := f.created[0]
	f.shell.ReclaimHiddenProbe()
	f.shell.ReclaimHiddenProbe()
	if countCall(probe.calls, "close") != 1 || f.shell.Visible() {
		t.Fatalf("probe reclaim calls = %v", probe.calls)
	}
	// Show racing after reclaim entered closing queues one visible replacement.
	f.shell.Show()
	f.removeWindow(probe.id)
	f.clock.advance(10 * time.Millisecond)
	if len(f.created) != 2 || !f.shell.Visible() || f.opts[1].URL != "/" {
		t.Fatalf("replacement after probe reclaim failed: count=%d opts=%+v", len(f.created), f.opts)
	}
	// Ack after replacement must not destroy replacement.
	f.shell.ReclaimHiddenProbe()
	if countCall(f.created[1].calls, "close") != 0 || !f.shell.Visible() {
		t.Fatal("late probe ack closed replacement window")
	}

	// Ack arriving during probe creation closes right after creation finishes.
	during := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	during.async = true
	during.shell.onApplicationStarted()
	during.shell.ReclaimHiddenProbe()
	during.flush()
	if len(during.created) != 1 || countCall(during.created[0].calls, "close") != 1 {
		t.Fatalf("ack during creation did not reclaim probe: count=%d calls=%v", len(during.created), during.created)
	}

	// User opens claimed probe and later closes -> normal 15s grace applies.
	claimed := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	claimed.shell.onApplicationStarted()
	claimedWin := claimed.created[0]
	claimed.shell.Show()
	claimed.shell.ReclaimHiddenProbe()
	if countCall(claimedWin.calls, "close") != 0 || !claimed.shell.Visible() {
		t.Fatal("reclaim closed user-claimed probe")
	}
	claimed.closeUser(claimedWin.id)
	claimed.clock.advance(14 * time.Second)
	if countCall(claimedWin.calls, "close") != 0 {
		t.Fatal("claimed probe bypassed grace period")
	}
	claimed.clock.advance(1 * time.Second)
	if countCall(claimedWin.calls, "close") != 1 {
		t.Fatal("claimed probe did not reclaim after grace period")
	}
}

func TestQuitFromEveryState(t *testing.T) {
	states := []string{"none", "creating", "open", "hidden", "closing"}
	for _, name := range states {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(Options{Name: "srv", StartHidden: name == "none"})
			if name == "creating" {
				f.async = true
				f.shell.Show()
			}
			f.shell.onApplicationStarted()
			switch name {
			case "hidden":
				f.closeUser(f.created[0].id)
			case "closing":
				f.closeUser(f.created[0].id)
				f.clock.advance(15 * time.Second)
			}
			f.shell.Quit()
			f.shell.Quit()
			f.flush()
			if f.shell.Visible() || f.quits != 1 || f.clock.activeTimers() != 0 {
				t.Fatalf("quit state wrong: visible=%t quits=%d timers=%d", f.shell.Visible(), f.quits, f.clock.activeTimers())
			}
			f.shell.Show()
			if f.shell.Visible() {
				t.Fatal("Show revived window after Quit")
			}
			event := application.NewWindowEvent()
			f.shell.onWindowClosing(1, event)
			if event.IsCancelled() {
				t.Fatal("close event cancelled during shutdown")
			}
		})
	}
}

func TestThemeChangesAcrossWindowLifetimes(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv", StartHidden: true})
	f.shell.onApplicationStarted()
	f.shell.onThemeChanged()
	if len(f.themes) != 0 {
		t.Fatal("theme applied with no window")
	}
	f.shell.Show()
	win1 := f.created[0]
	f.shell.onWindowRuntimeReady(win1.id)
	f.closeUser(win1.id)
	f.shell.onThemeChanged()
	f.clock.advance(15 * time.Second)
	f.removeWindow(win1.id)
	f.clock.advance(10 * time.Millisecond)
	f.shell.onThemeChanged()
	f.shell.Show()
	win2 := f.created[1]
	f.shell.onWindowRuntimeReady(win2.id)
	if len(f.themes) != 3 {
		t.Fatalf("theme applications = %d, want 3 (%v)", len(f.themes), f.themes)
	}
}

func TestDelayedCloseDoesNotOverwriteShow(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "srv"})
	f.shell.onApplicationStarted()
	win := f.created[0]
	f.shell.onWindowRuntimeReady(win.id)

	f.async = true
	if !f.closeUser(win.id) {
		t.Fatal("close must cancel synchronously")
	}
	f.shell.Show()
	f.flush()

	if !f.shell.Visible() || countCall(win.calls, "hide") != 0 || f.clock.activeTimers() != 0 {
		t.Fatalf("delayed close overwrote Show: visible=%t calls=%v timers=%d", f.shell.Visible(), win.calls, f.clock.activeTimers())
	}
	f.clock.advance(15 * time.Second)
	if countCall(win.calls, "close") != 0 || !f.shell.Visible() {
		t.Fatalf("window reclaimed after Show beat queued hide: calls=%v", win.calls)
	}
}

func TestNoExecJSBeforeRuntimeReadyAndProbeOpenedEarly(t *testing.T) {
	probe := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	probe.shell.onApplicationStarted()
	probeWin := probe.created[0]
	if len(probeWin.js) != 0 {
		t.Fatalf("ExecJS ran before WindowRuntimeReady on probe: %v", probeWin.js)
	}
	probe.shell.Show()
	if !probe.shell.Visible() || len(probeWin.js) != 0 {
		t.Fatalf("Show before WindowRuntimeReady queued ExecJS: visible=%t js=%v", probe.shell.Visible(), probeWin.js)
	}
	probe.shell.onWindowRuntimeReady(probeWin.id)
	if len(probeWin.js) != 1 || probeWin.js[0] != visibilityVisibleJS {
		t.Fatalf("probe ready JS = %v, want single visible signal", probeWin.js)
	}

	vis := newLifecycleFixture(Options{Name: "srv", StartHidden: false})
	vis.shell.onApplicationStarted()
	visWin := vis.created[0]
	if len(visWin.js) != 0 {
		t.Fatalf("ExecJS ran before WindowRuntimeReady on visible window: %v", visWin.js)
	}
	vis.closeUser(visWin.id)
	if vis.shell.Visible() || len(visWin.js) != 0 {
		t.Fatalf("close before WindowRuntimeReady queued ExecJS: visible=%t js=%v", vis.shell.Visible(), visWin.js)
	}
	vis.shell.onWindowRuntimeReady(visWin.id)
	if len(visWin.js) != 1 || visWin.js[0] != visibilityHiddenJS {
		t.Fatalf("closed window ready JS = %v, want single hidden signal", visWin.js)
	}
}

func TestReentrantShowInsideCreateWindow(t *testing.T) {
	f := newLifecycleFixture(Options{Name: "cli", StartHidden: true, WarmStartHidden: true})
	f.makeWin = func(opts application.WebviewWindowOptions, id uint) (*fakeWindow, bool) {
		f.shell.Show()
		f.shell.Show()
		return &fakeWindow{id: id, visible: !opts.Hidden, hwnd: unsafe.Pointer(new(byte))}, true
	}
	f.shell.onApplicationStarted()
	if len(f.created) != 1 || !f.shell.Visible() {
		t.Fatalf("reentrant Show wrong: count=%d visible=%t", len(f.created), f.shell.Visible())
	}
	win := f.created[0]
	if countCall(win.calls, "show") != 1 || countCall(win.calls, "unminimize") != 1 || countCall(win.calls, "focus") != 1 {
		t.Fatalf("reentrant Show did not restore window: calls=%v", win.calls)
	}
	if len(win.js) != 0 {
		t.Fatalf("ExecJS ran before WindowRuntimeReady: %v", win.js)
	}
	f.shell.onWindowRuntimeReady(win.id)
	if len(win.js) != 1 || win.js[0] != visibilityVisibleJS {
		t.Fatalf("ready JS after reentrant Show = %v", win.js)
	}
	f.shell.ReclaimHiddenProbe()
	if countCall(win.calls, "close") != 0 || !f.shell.Visible() {
		t.Fatal("probe reclaim closed window claimed synchronously during creation")
	}
}

func countCall(calls []string, target string) int {
	n := 0
	for _, c := range calls {
		if c == target {
			n++
		}
	}
	return n
}

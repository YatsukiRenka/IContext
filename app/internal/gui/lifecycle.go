package gui

import (
	"fmt"

	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type windowState int

const (
	stateNone windowState = iota
	stateCreating
	stateOpen
	stateHidden
	stateClosing
)

const (
	visibilityVisibleJS = `(function(v){document.documentElement.dataset.icontextHidden=v?"false":"true";window.dispatchEvent(new CustomEvent("icontext:visibility",{detail:v}));})(true);`
	visibilityHiddenJS  = `(function(v){document.documentElement.dataset.icontextHidden=v?"false":"true";window.dispatchEvent(new CustomEvent("icontext:visibility",{detail:v}));})(false);`
)

func visibilityJS(visible bool) string {
	if visible {
		return visibilityVisibleJS
	}
	return visibilityHiddenJS
}

func (s *Shell) onApplicationStarted() {
	s.mu.Lock()
	if s.shuttingDown || s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	if s.state != stateNone {
		s.mu.Unlock()
		return
	}
	hidden := s.options.StartHidden && !s.pendingOpen
	isProbe := hidden && s.options.WarmStartHidden
	if hidden && !isProbe {
		s.mu.Unlock()
		return
	}
	s.pendingOpen = false
	s.probeEligible = isProbe
	s.pendingProbeReclaim = false
	s.visSeq++
	gen := s.beginCreationLocked()
	s.mu.Unlock()
	s.dispatch(func() { s.runCreateWindow(gen, hidden, isProbe) })
}

func (s *Shell) beginCreationLocked() uint64 {
	s.generation++
	s.state = stateCreating
	s.creatingWindowID = 0
	s.runtimeReadyDuringCreate = false
	s.awaitingRuntimeReady = true
	return s.generation
}

func (s *Shell) Show() {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return
	}
	s.visSeq++
	s.probeEligible = false
	s.pendingProbeReclaim = false
	if !s.started {
		s.pendingOpen = true
		s.mu.Unlock()
		return
	}
	switch s.state {
	case stateNone:
		s.pendingOpen = false
		gen := s.beginCreationLocked()
		s.mu.Unlock()
		s.dispatch(func() { s.runCreateWindow(gen, false, false) })
	case stateCreating:
		s.pendingOpen = true
		s.mu.Unlock()
	case stateOpen:
		gen, win := s.generation, s.window
		s.mu.Unlock()
		s.dispatch(func() { s.restoreWindow(gen, win, false) })
	case stateHidden:
		s.stopGraceTimerLocked()
		s.state = stateOpen
		s.pendingOpen = false
		gen, win := s.generation, s.window
		s.mu.Unlock()
		s.dispatch(func() { s.restoreWindow(gen, win, true) })
	case stateClosing:
		s.pendingOpen = true
		s.recheckBackedOffRemoval()
	default:
		s.mu.Unlock()
	}
}

func (s *Shell) recheckBackedOffRemoval() {
	if !s.removalBackedOff || s.windowID == 0 {
		s.mu.Unlock()
		return
	}
	s.stopRemovalTimerLocked()
	s.removalBackedOff = false
	gen, rGen, id := s.generation, s.removalGen, s.windowID
	s.mu.Unlock()
	s.dispatch(func() { s.pollRemoval(gen, rGen, id) })
}

func (s *Shell) restoreWindow(gen uint64, win shellWindow, notify bool) {
	s.mu.Lock()
	valid := !s.shuttingDown && s.state == stateOpen && s.generation == gen && s.window == win && win != nil
	sendJS := notify && !s.awaitingRuntimeReady
	s.mu.Unlock()
	if !valid {
		return
	}
	win.Show()
	win.UnMinimise()
	win.Focus()
	if sendJS {
		win.ExecJS(visibilityVisibleJS)
	}
}

func (s *Shell) Visible() bool {
	s.mu.Lock()
	visible := !s.shuttingDown && s.state == stateOpen
	s.mu.Unlock()
	return visible
}

func (s *Shell) ReclaimHiddenProbe() {
	s.mu.Lock()
	if s.shuttingDown || !s.probeEligible {
		s.mu.Unlock()
		return
	}
	if s.state == stateCreating {
		s.pendingProbeReclaim = true
		s.mu.Unlock()
		return
	}
	if s.state != stateHidden || s.window == nil {
		s.probeEligible = false
		s.pendingProbeReclaim = false
		s.mu.Unlock()
		return
	}
	s.probeEligible = false
	s.pendingProbeReclaim = false
	s.stopGraceTimerLocked()
	s.visSeq++
	gen, win, id := s.generation, s.window, s.windowID
	s.state = stateClosing
	s.mu.Unlock()
	s.dispatch(func() { s.closeGeneration(gen, win, id) })
}

func (s *Shell) Quit() {
	if !s.beginShutdown() {
		return
	}
	if s.quitApp != nil {
		s.dispatch(s.quitApp)
	}
}

func (s *Shell) markShuttingDown() {
	s.beginShutdown()
}

func (s *Shell) beginShutdown() bool {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return false
	}
	s.shuttingDown = true
	s.generation++
	s.visSeq++
	s.stopGraceTimerLocked()
	s.stopRemovalTimerLocked()
	s.window = nil
	s.windowID = 0
	s.creatingWindowID = 0
	s.pendingOpen = false
	s.probeEligible = false
	s.pendingProbeReclaim = false
	s.runtimeReadyDuringCreate = false
	s.awaitingRuntimeReady = false
	s.state = stateNone
	s.mu.Unlock()
	return true
}

func (s *Shell) isShuttingDown() bool {
	s.mu.Lock()
	shuttingDown := s.shuttingDown
	s.mu.Unlock()
	return shuttingDown
}

func (s *Shell) runCreateWindow(gen uint64, hidden, isProbe bool) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateCreating || s.generation != gen {
		s.mu.Unlock()
		return
	}
	options, mica := s.options, s.mica
	s.mu.Unlock()

	theme := s.readThemeOrDefault()
	win := s.createWindow(windowOptionsFor(options, theme, mica, hidden, isProbe))
	if win == nil {
		s.handleCreateFailure(gen, nil, "window creation returned nil")
		return
	}
	id := win.ID()
	exists := s.windowExists(id)
	nativeOK := exists && s.validateNative(win)
	if !exists || !nativeOK {
		s.handleCreateFailure(gen, win, fmt.Sprintf("window %d initialization failed (registered=%t, native=%t)", id, exists, nativeOK))
		return
	}
	s.publishCreatedWindow(gen, win, id, hidden, isProbe, theme)
}

func (s *Shell) handleCreateFailure(gen uint64, win shellWindow, message string) {
	s.diag(message)
	var cleanupWin shellWindow
	var cleanupID uint
	s.mu.Lock()
	if s.shuttingDown || s.state != stateCreating || s.generation != gen {
		s.mu.Unlock()
		return
	}
	s.pendingOpen = false
	s.probeEligible = false
	s.pendingProbeReclaim = false
	s.creatingWindowID = 0
	s.runtimeReadyDuringCreate = false
	s.awaitingRuntimeReady = false
	s.visSeq++
	if win != nil {
		cleanupID = win.ID()
	}
	s.mu.Unlock()

	if cleanupID != 0 && s.windowExists(cleanupID) {
		s.mu.Lock()
		if !s.shuttingDown && s.state == stateCreating && s.generation == gen {
			s.window = win
			s.windowID = cleanupID
			s.state = stateClosing
			cleanupWin = win
		}
		s.mu.Unlock()
		if cleanupWin != nil {
			s.closeGeneration(gen, cleanupWin, cleanupID)
			return
		}
	}
	s.mu.Lock()
	if !s.shuttingDown && s.state == stateCreating && s.generation == gen {
		s.window = nil
		s.windowID = 0
		s.state = stateNone
	}
	s.mu.Unlock()
}

func (s *Shell) publishCreatedWindow(gen uint64, win shellWindow, id uint, hidden, isProbe bool, theme config.Theme) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateCreating || s.generation != gen {
		s.mu.Unlock()
		if s.windowExists(id) {
			win.Close()
		}
		return
	}
	s.window = win
	s.windowID = id
	s.creatingWindowID = 0
	ready := s.runtimeReadyDuringCreate
	s.runtimeReadyDuringCreate = false
	s.awaitingRuntimeReady = !ready
	s.visSeq++
	mica := s.mica

	if s.pendingOpen {
		s.pendingOpen = false
		s.probeEligible = false
		s.pendingProbeReclaim = false
		s.state = stateOpen
		s.mu.Unlock()
		s.applyThemeSafe(win, theme, mica)
		win.Show()
		win.UnMinimise()
		win.Focus()
		if ready {
			win.ExecJS(visibilityVisibleJS)
		}
		return
	}
	if isProbe && s.probeEligible && s.pendingProbeReclaim {
		s.probeEligible = false
		s.pendingProbeReclaim = false
		s.awaitingRuntimeReady = false
		s.state = stateClosing
		s.mu.Unlock()
		s.closeGeneration(gen, win, id)
		return
	}
	if hidden {
		s.state = stateHidden
		s.mu.Unlock()
		if ready {
			s.applyThemeSafe(win, theme, mica)
			win.ExecJS(visibilityHiddenJS)
		}
		return
	}
	s.probeEligible = false
	s.pendingProbeReclaim = false
	s.state = stateOpen
	s.mu.Unlock()
	if ready {
		s.applyThemeSafe(win, theme, mica)
		win.ExecJS(visibilityVisibleJS)
	}
}

func (s *Shell) onWindowCreated(window application.Window) {
	if window == nil {
		return
	}
	id := window.ID()
	s.mu.Lock()
	if s.state == stateCreating {
		s.creatingWindowID = id
	}
	s.mu.Unlock()
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		s.onWindowClosing(id, event)
	})
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		s.onWindowRuntimeReady(id)
	})
}

func (s *Shell) onWindowClosing(id uint, event *application.WindowEvent) {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return
	}
	if s.state == stateClosing && s.windowID == id {
		s.mu.Unlock()
		return
	}
	if s.state == stateCreating && s.creatingWindowID == id {
		s.mu.Unlock()
		event.Cancel()
		return
	}
	if s.windowID != id || s.window == nil {
		s.mu.Unlock()
		return
	}
	if s.state == stateHidden {
		s.mu.Unlock()
		event.Cancel()
		return
	}
	if s.state != stateOpen {
		s.mu.Unlock()
		return
	}
	s.visSeq++
	seq := s.visSeq
	gen, win := s.generation, s.window
	s.mu.Unlock()
	event.Cancel()
	s.dispatch(func() { s.hideCurrentWindow(gen, seq, win) })
}

func (s *Shell) hideCurrentWindow(gen, seq uint64, win shellWindow) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateOpen || s.generation != gen || s.visSeq != seq || s.window != win {
		s.mu.Unlock()
		return
	}
	s.state = stateHidden
	s.probeEligible = false
	s.pendingProbeReclaim = false
	sendJS := !s.awaitingRuntimeReady
	s.stopGraceTimerLocked()
	s.graceGen++
	timerGen := s.graceGen
	grace := s.gracePeriod
	s.mu.Unlock()

	win.Hide()
	if sendJS {
		win.ExecJS(visibilityHiddenJS)
	}

	timer := s.afterFunc(grace, func() {
		s.dispatch(func() { s.expireGrace(gen, timerGen) })
	})
	s.mu.Lock()
	if s.shuttingDown || s.state != stateHidden || s.generation != gen || s.graceGen != timerGen {
		s.mu.Unlock()
		timer.Stop()
		return
	}
	s.graceTimer = timer
	s.mu.Unlock()
}

func (s *Shell) expireGrace(winGen, timerGen uint64) {
	s.mu.Lock()
	if s.shuttingDown || s.generation != winGen || s.graceGen != timerGen {
		s.mu.Unlock()
		return
	}
	if s.state != stateHidden || s.window == nil || s.pendingOpen || s.probeEligible {
		s.mu.Unlock()
		return
	}
	s.stopGraceTimerLocked()
	s.visSeq++
	win, id := s.window, s.windowID
	s.state = stateClosing
	s.mu.Unlock()
	s.closeGeneration(winGen, win, id)
}

func (s *Shell) closeGeneration(gen uint64, win shellWindow, id uint) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateClosing || s.generation != gen || s.windowID != id {
		s.mu.Unlock()
		return
	}
	s.stopRemovalTimerLocked()
	s.removalStartedAt = s.now()
	s.removalWarned = false
	s.removalBackedOff = false
	rGen := s.removalGen
	s.mu.Unlock()

	win.Close()
	s.pollRemoval(gen, rGen, id)
}

func (s *Shell) pollRemoval(gen, rGen uint64, id uint) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateClosing || s.generation != gen || s.removalGen != rGen || s.windowID != id {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	if !s.windowExists(id) {
		s.finishRemoval(gen, rGen)
		return
	}
	warn := false
	s.mu.Lock()
	if s.shuttingDown || s.state != stateClosing || s.generation != gen || s.removalGen != rGen {
		s.mu.Unlock()
		return
	}
	interval := s.removalInterval
	if s.now().Sub(s.removalStartedAt) >= s.removalWarnAfter {
		interval = s.removalBackoffInterval
		s.removalBackedOff = true
		if !s.removalWarned {
			s.removalWarned = true
			warn = true
		}
	}
	s.mu.Unlock()
	if warn {
		s.diag(fmt.Sprintf("window %d removal still pending after %s", id, s.removalWarnAfter))
	}
	timer := s.afterFunc(interval, func() {
		s.dispatch(func() { s.pollRemoval(gen, rGen, id) })
	})
	s.mu.Lock()
	if s.shuttingDown || s.state != stateClosing || s.generation != gen || s.removalGen != rGen {
		s.mu.Unlock()
		timer.Stop()
		return
	}
	s.removalTimer = timer
	s.mu.Unlock()
}

func (s *Shell) finishRemoval(gen, rGen uint64) {
	s.mu.Lock()
	if s.shuttingDown || s.state != stateClosing || s.generation != gen || s.removalGen != rGen {
		s.mu.Unlock()
		return
	}
	s.stopRemovalTimerLocked()
	s.window = nil
	s.windowID = 0
	s.creatingWindowID = 0
	s.awaitingRuntimeReady = false
	s.visSeq++
	s.state = stateNone
	if !s.pendingOpen {
		s.mu.Unlock()
		return
	}
	s.pendingOpen = false
	s.probeEligible = false
	s.pendingProbeReclaim = false
	nextGen := s.beginCreationLocked()
	s.mu.Unlock()
	s.dispatch(func() { s.runCreateWindow(nextGen, false, false) })
}

func (s *Shell) onWindowRuntimeReady(id uint) {
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return
	}
	if s.state == stateCreating && s.creatingWindowID == id {
		s.runtimeReadyDuringCreate = true
		s.mu.Unlock()
		return
	}
	if s.windowID != id || s.window == nil || (s.state != stateOpen && s.state != stateHidden) {
		s.mu.Unlock()
		return
	}
	s.awaitingRuntimeReady = false
	gen, win := s.generation, s.window
	s.mu.Unlock()

	theme := s.readThemeOrDefault()
	s.dispatch(func() {
		s.mu.Lock()
		if s.shuttingDown || s.generation != gen || s.window != win || (s.state != stateOpen && s.state != stateHidden) {
			s.mu.Unlock()
			return
		}
		visible := s.state == stateOpen
		mica := s.mica
		s.mu.Unlock()
		s.applyThemeSafe(win, theme, mica)
		win.ExecJS(visibilityJS(visible))
	})
}

func (s *Shell) onThemeChanged() {
	s.applyThemeToCurrent(s.readThemeOrDefault())
}

func (s *Shell) applyThemeToCurrent(theme config.Theme) {
	s.mu.Lock()
	if s.shuttingDown || s.window == nil || (s.state != stateOpen && s.state != stateHidden) {
		s.mu.Unlock()
		return
	}
	gen, win, mica := s.generation, s.window, s.mica
	s.mu.Unlock()
	s.dispatch(func() {
		s.mu.Lock()
		valid := !s.shuttingDown && s.generation == gen && s.window == win && (s.state == stateOpen || s.state == stateHidden)
		s.mu.Unlock()
		if valid {
			s.applyThemeSafe(win, theme, mica)
		}
	})
}

func (s *Shell) applyThemeSafe(win shellWindow, theme config.Theme, mica bool) {
	if s.applyTheme != nil {
		s.applyTheme(win, theme, mica)
	}
}

func (s *Shell) readThemeOrDefault() config.Theme {
	if s.themes == nil {
		return config.ThemeSystem
	}
	theme, err := s.themes.currentTheme()
	if err != nil {
		s.diag("read theme failed: " + err.Error())
		return config.ThemeSystem
	}
	return theme
}

func (s *Shell) diag(message string) {
	if s.logDiag != nil {
		s.logDiag(message)
	}
}

func (s *Shell) stopGraceTimerLocked() {
	s.graceGen++
	if s.graceTimer != nil {
		s.graceTimer.Stop()
		s.graceTimer = nil
	}
}

func (s *Shell) stopRemovalTimerLocked() {
	s.removalGen++
	if s.removalTimer != nil {
		s.removalTimer.Stop()
		s.removalTimer = nil
	}
}

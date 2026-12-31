package gui

import (
	"bytes"
	"reflect"
	"testing"
	"testing/fstest"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeWindow struct {
	id      uint
	calls   []string
	js      []string
	visible bool
	hwnd    unsafe.Pointer
	bg      application.RGBA
}

func (w *fakeWindow) ID() uint { return w.id }

func (w *fakeWindow) Show() application.Window {
	w.calls = append(w.calls, "show")
	w.visible = true
	return nil
}

func (w *fakeWindow) Hide() application.Window {
	w.calls = append(w.calls, "hide")
	w.visible = false
	return nil
}

func (w *fakeWindow) UnMinimise() {
	w.calls = append(w.calls, "unminimize")
}

func (w *fakeWindow) Focus() {
	w.calls = append(w.calls, "focus")
}

func (w *fakeWindow) Close() {
	w.calls = append(w.calls, "close")
}

func (w *fakeWindow) ExecJS(js string) {
	w.calls = append(w.calls, "execjs")
	w.js = append(w.js, js)
}

func (w *fakeWindow) IsVisible() bool { return w.visible }

func (w *fakeWindow) NativeWindow() unsafe.Pointer { return w.hwnd }

func (w *fakeWindow) SetBackgroundColour(color application.RGBA) application.Window {
	w.bg = color
	w.calls = append(w.calls, "bg")
	return nil
}

type fakeTray struct {
	icon    []byte
	tooltip string
}

func (t *fakeTray) SetIcon(icon []byte) *application.SystemTray {
	t.icon = append([]byte(nil), icon...)
	return nil
}

func (t *fakeTray) SetTooltip(tooltip string) {
	t.tooltip = tooltip
}

func TestCloseHidesAndShowRestores(t *testing.T) {
	window := &fakeWindow{id: 1, visible: true}
	shell := &Shell{
		state:       stateOpen,
		window:      window,
		windowID:    1,
		generation:  1,
		started:     true,
		gracePeriod: defaultGracePeriod,
		dispatch:    func(fn func()) { fn() },
		afterFunc:   newFakeClock().afterFunc,
	}
	event := application.NewWindowEvent()
	shell.onWindowClosing(window.ID(), event)
	if !event.IsCancelled() {
		t.Fatal("close must be cancelled before hiding the window")
	}
	shell.Show()
	want := []string{"hide", "execjs", "show", "unminimize", "focus", "execjs"}
	if !reflect.DeepEqual(window.calls, want) {
		t.Fatalf("window calls = %v, want %v", window.calls, want)
	}
}

func TestSetState(t *testing.T) {
	icons := DefaultTrayIcons()
	tray := &fakeTray{}
	shell := &Shell{tray: tray, icons: icons, dispatch: func(fn func()) { fn() }}
	cases := []struct {
		state State
		icon  []byte
	}{
		{OK, icons.OK},
		{Degraded, icons.Degraded},
		{Offline, icons.Offline},
	}
	for _, test := range cases {
		if err := shell.SetState(test.state, string(test.state)); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(tray.icon, test.icon) || tray.tooltip != string(test.state) {
			t.Fatalf("wrong icon or tooltip for %s", test.state)
		}
	}
	if err := shell.SetState(State("invalid"), "invalid"); err == nil {
		t.Fatal("invalid state was accepted")
	}
	if !bytes.Equal(tray.icon, icons.Offline) || tray.tooltip != "offline" {
		t.Fatal("invalid state changed the tray")
	}
}

func TestActionsWaitForGUIDispatch(t *testing.T) {
	window := &fakeWindow{id: 1, visible: true}
	tray := &fakeTray{}
	var pending []func()
	shell := &Shell{
		state:       stateOpen,
		window:      window,
		windowID:    1,
		generation:  1,
		started:     true,
		gracePeriod: defaultGracePeriod,
		tray:        tray,
		icons:       DefaultTrayIcons(),
		dispatch: func(fn func()) {
			pending = append(pending, fn)
		},
		afterFunc: newFakeClock().afterFunc,
	}
	shell.Show()
	if err := shell.SetState(Degraded, "starting"); err != nil {
		t.Fatal(err)
	}
	event := application.NewWindowEvent()
	shell.onWindowClosing(window.ID(), event)
	if !event.IsCancelled() {
		t.Fatal("close must be cancelled without waiting for GUI dispatch")
	}
	if len(window.calls) != 0 || len(tray.icon) != 0 {
		t.Fatal("native actions ran before GUI dispatch")
	}
	for _, fn := range pending {
		fn()
	}
	want := []string{"show", "unminimize", "focus", "hide", "execjs"}
	if !reflect.DeepEqual(window.calls, want) {
		t.Fatalf("window calls = %v, want %v", window.calls, want)
	}
	if !bytes.Equal(tray.icon, shell.icons.Degraded) || tray.tooltip != "starting" {
		t.Fatal("queued tray update was lost")
	}
}

func TestNewRejectsInvalidOptionsBeforeNativeStartup(t *testing.T) {
	cases := []Options{
		{},
		{Name: "IContext Test"},
		{Name: "IContext Test", Assets: fstest.MapFS{}},
		{Name: "IContext Test", Assets: fstest.MapFS{"index.html/child": {Data: []byte("test")}}},
	}
	for _, options := range cases {
		if _, err := New(options); err == nil {
			t.Fatal("invalid options were accepted")
		}
	}
}

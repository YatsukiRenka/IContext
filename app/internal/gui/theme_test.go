package gui

import (
	"errors"
	"testing"

	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type failedThemeStore struct{}

func (failedThemeStore) GetTheme() (config.Theme, error) { return config.ThemeLight, nil }
func (failedThemeStore) SetTheme(config.Theme) error     { return errors.New("fake save failure") }

func TestThemeOnlyAppliesAfterPersistence(t *testing.T) {
	service := newThemeService(failedThemeStore{})
	var applied []config.Theme
	service.apply = func(theme config.Theme) { applied = append(applied, theme) }
	if err := service.SetTheme(config.ThemeDark); err == nil || len(applied) != 0 {
		t.Fatal("failed theme save changed the native theme")
	}
	service.store = &memoryThemeStore{theme: config.ThemeSystem}
	if err := service.SetTheme(config.ThemeDark); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != config.ThemeDark {
		t.Fatalf("native themes = %v", applied)
	}
	if err := service.SyncTheme(config.ThemeLight); err != nil {
		t.Fatal(err)
	}
	theme, err := service.GetTheme()
	if err != nil || theme != config.ThemeDark {
		t.Fatal("resolved theme synchronization changed the saved preference")
	}
	if err := service.SetTheme(config.Theme("invalid")); err == nil {
		t.Fatal("invalid preference accepted")
	}
	if err := service.SyncTheme(config.ThemeSystem); err == nil {
		t.Fatal("unresolved native theme accepted")
	}
}

func TestThemeServiceReleasesLockBeforeApply(t *testing.T) {
	service := newThemeService(&memoryThemeStore{theme: config.ThemeLight})
	reentered := false
	service.apply = func(config.Theme) {
		if !reentered {
			reentered = true
			if _, err := service.currentTheme(); err != nil {
				t.Errorf("re-entrant currentTheme failed: %v", err)
			}
		}
	}
	if err := service.SetTheme(config.ThemeDark); err != nil || !reentered {
		t.Fatalf("SetTheme re-entry = %v, %t", err, reentered)
	}
}

func TestWindowThemeResolvesSystemExplicitly(t *testing.T) {
	resolved := windowTheme(config.ThemeSystem)
	if resolved != application.Light && resolved != application.Dark {
		t.Fatalf("system theme returned %v, want Light or Dark", resolved)
	}
	if windowTheme(config.ThemeLight) != application.Light {
		t.Fatal("light theme did not map to Light")
	}
	if windowTheme(config.ThemeDark) != application.Dark {
		t.Fatal("dark theme did not map to Dark")
	}
}

func TestFluentWindowOptions(t *testing.T) {
	options := Options{Name: "test", Title: "test", StartHidden: true}
	for _, mica := range []bool{false, true} {
		window := windowOptions(options, config.ThemeDark, mica)
		if window.Width != 1180 || window.Height != 760 || window.MinWidth != 960 || window.MinHeight != 640 {
			t.Fatal("incorrect Fluent window dimensions")
		}
		if window.DisableResize || !window.Hidden || window.Windows.Theme != application.Dark {
			t.Fatal("window behavior or initial theme changed")
		}
		if window.URL != "/" {
			t.Fatalf("ordinary window URL = %q, want /", window.URL)
		}
		if mica && (window.BackgroundType != application.BackgroundTypeTranslucent || window.Windows.BackdropType != application.Mica) {
			t.Fatal("Mica window must use a transparent webview")
		}
		if !mica && (window.BackgroundType != application.BackgroundTypeSolid || window.BackgroundColour.Alpha != 255) {
			t.Fatal("older Windows must use an opaque fallback")
		}
	}
	probe := windowOptionsFor(options, config.ThemeLight, false, true, true)
	if probe.URL != "/?probe=1" || !probe.Hidden {
		t.Fatalf("probe options = %+v", probe)
	}
	reopened := windowOptionsFor(Options{Name: "test", StartHidden: true, WarmStartHidden: true}, config.ThemeLight, false, false, false)
	if reopened.URL != "/" || reopened.Hidden {
		t.Fatalf("reopened non-probe options = %+v", reopened)
	}
}

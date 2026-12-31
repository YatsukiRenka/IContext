package gui

import (
	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

func supportsMica() bool {
	return w32.SupportsBackdropTypes()
}

func systemDark() bool {
	return w32.IsCurrentlyDarkMode()
}

func applyWindowTheme(window shellWindow, theme config.Theme, mica bool) {
	if window == nil {
		return
	}
	if !w32.IsCurrentlyHighContrastMode() {
		if hwnd := window.NativeWindow(); hwnd != nil {
			w32.SetTheme(uintptr(hwnd), resolveTheme(theme) == config.ThemeDark)
		}
	}
	if !mica {
		window.SetBackgroundColour(themeBackground(theme))
	}
}

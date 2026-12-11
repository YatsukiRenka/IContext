package gui

import (
	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

func supportsMica() bool {
	return w32.SupportsBackdropTypes()
}

func systemDark() bool {
	return w32.IsCurrentlyDarkMode()
}

func applyWindowTheme(window *application.WebviewWindow, theme config.Theme, mica bool) {
	if !w32.IsCurrentlyHighContrastMode() {
		dark := theme == config.ThemeDark || (theme == config.ThemeSystem && systemDark())
		w32.SetTheme(uintptr(window.NativeWindow()), dark)
	}
	if !mica {
		window.SetBackgroundColour(themeBackground(theme))
	}
}

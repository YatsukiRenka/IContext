//go:build !windows

package gui

import (
	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func supportsMica() bool { return false }
func systemDark() bool   { return false }

func applyWindowTheme(window *application.WebviewWindow, theme config.Theme, _ bool) {
	window.SetBackgroundColour(themeBackground(theme))
}

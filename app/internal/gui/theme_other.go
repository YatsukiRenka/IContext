//go:build !windows

package gui

import "icontext/internal/config"

func supportsMica() bool { return false }
func systemDark() bool   { return false }

func applyWindowTheme(window shellWindow, theme config.Theme, _ bool) {
	if window == nil {
		return
	}
	window.SetBackgroundColour(themeBackground(theme))
}

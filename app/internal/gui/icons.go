package gui

import (
	_ "embed"
	"fmt"
)

//go:generate go run ./icons/generate.go -root ../..

//go:embed icons/ok.ico
var okIcon []byte

//go:embed icons/degraded.ico
var degradedIcon []byte

//go:embed icons/offline.ico
var offlineIcon []byte

func DefaultTrayIcons() TrayIcons {
	return TrayIcons{
		OK:       append([]byte(nil), okIcon...),
		Degraded: append([]byte(nil), degradedIcon...),
		Offline:  append([]byte(nil), offlineIcon...),
	}
}

func (icons TrayIcons) withDefaults() TrayIcons {
	defaults := DefaultTrayIcons()
	if len(icons.OK) == 0 {
		icons.OK = defaults.OK
	}
	if len(icons.Degraded) == 0 {
		icons.Degraded = defaults.Degraded
	}
	if len(icons.Offline) == 0 {
		icons.Offline = defaults.Offline
	}
	return icons
}

func (icons TrayIcons) forState(state State) ([]byte, error) {
	switch state {
	case OK:
		return icons.OK, nil
	case Degraded:
		return icons.Degraded, nil
	case Offline:
		return icons.Offline, nil
	default:
		return nil, fmt.Errorf("unknown tray state %q", state)
	}
}

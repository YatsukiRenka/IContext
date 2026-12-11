package winutil

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type RunKey interface {
	Get(name string) (string, error)
	Set(name, command string) error
	Delete(name string) error
}

type Autostart struct {
	name string
	key  RunKey
}

func NewAutostart(name string, key RunKey) (*Autostart, error) {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\x00\r\n") {
		return nil, errors.New("valid app name is required")
	}
	if key == nil {
		return nil, errors.New("Run key access is required")
	}
	return &Autostart{name: name, key: key}, nil
}

// Get returns the registered command, or an empty string when autostart is disabled.
func (a *Autostart) Get() (string, error) {
	command, err := a.key.Get(a.name)
	if err != nil {
		return "", fmt.Errorf("read autostart: %w", err)
	}
	return command, nil
}

func (a *Autostart) Enable(executable string) error {
	if !filepath.IsAbs(executable) || strings.ContainsAny(executable, "\"\x00\r\n") {
		return errors.New("absolute executable path without quotes or control characters is required")
	}
	if !strings.EqualFold(filepath.Ext(executable), ".exe") {
		return errors.New("executable path must end in .exe")
	}
	command := "\"" + executable + "\" -minimized"
	if err := a.key.Set(a.name, command); err != nil {
		return fmt.Errorf("enable autostart: %w", err)
	}
	return nil
}

func (a *Autostart) Disable() error {
	if err := a.key.Delete(a.name); err != nil {
		return fmt.Errorf("disable autostart: %w", err)
	}
	return nil
}

package config

import (
	"encoding/json"
	"errors"
	"path/filepath"
)

type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

func (theme Theme) Valid() bool {
	return theme == ThemeSystem || theme == ThemeLight || theme == ThemeDark
}

func (theme Theme) OrSystem() Theme {
	if !theme.Valid() {
		return ThemeSystem
	}
	return theme
}

type ThemeStore struct {
	path string
}

func NewServerThemeStore(dataDir string) *ThemeStore {
	return &ThemeStore{path: filepath.Join(dataDir, "server.json")}
}

func NewClientThemeStore(dataDir string) *ThemeStore {
	return &ThemeStore{path: filepath.Join(dataDir, "client.json")}
}

func (store *ThemeStore) GetTheme() (Theme, error) {
	saveMu.Lock()
	defer saveMu.Unlock()
	return preservedTheme(store.path, ThemeSystem)
}

func (store *ThemeStore) SetTheme(theme Theme) error {
	if !theme.Valid() {
		return errors.New("config: theme must be system, light, or dark")
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	fields := make(map[string]json.RawMessage)
	if _, err := readJSON(store.path, &fields); err != nil {
		return err
	}
	encoded, err := json.Marshal(theme)
	if err != nil {
		return err
	}
	fields["theme"] = encoded
	return writeJSON(store.path, fields)
}

// Core settings snapshots can predate a theme change. Preserve the independently
// saved preference without restarting gateways or re-encrypting their secrets.
func preservedTheme(path string, fallback Theme) (Theme, error) {
	var fields struct {
		Theme *Theme `json:"theme"`
	}
	if _, err := readJSON(path, &fields); err != nil {
		return "", err
	}
	if fields.Theme == nil {
		return fallback.OrSystem(), nil
	}
	return fields.Theme.OrSystem(), nil
}

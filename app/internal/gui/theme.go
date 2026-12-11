package gui

import (
	"errors"
	"sync"

	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type ThemeStore interface {
	GetTheme() (config.Theme, error)
	SetTheme(config.Theme) error
}

type ThemeService struct {
	mu    sync.Mutex
	store ThemeStore
	apply func(config.Theme)
}

func newThemeService(store ThemeStore) *ThemeService {
	if store == nil {
		store = &memoryThemeStore{theme: config.ThemeSystem}
	}
	return &ThemeService{store: store}
}

func (service *ThemeService) GetTheme() (config.Theme, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	theme, err := service.store.GetTheme()
	if err != nil {
		return "", err
	}
	theme = theme.OrSystem()
	if service.apply != nil {
		service.apply(theme)
	}
	return theme, nil
}

func (service *ThemeService) SetTheme(theme config.Theme) error {
	if !theme.Valid() {
		return errors.New("theme must be system, light, or dark")
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if err := service.store.SetTheme(theme); err != nil {
		return err
	}
	if service.apply != nil {
		service.apply(theme)
	}
	return nil
}

func (service *ThemeService) SyncTheme(theme config.Theme) error {
	if theme != config.ThemeLight && theme != config.ThemeDark {
		return errors.New("resolved theme must be light or dark")
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.apply != nil {
		service.apply(theme)
	}
	return nil
}

type memoryThemeStore struct {
	theme config.Theme
}

func (store *memoryThemeStore) GetTheme() (config.Theme, error) {
	return store.theme, nil
}

func (store *memoryThemeStore) SetTheme(theme config.Theme) error {
	store.theme = theme
	return nil
}

func windowTheme(theme config.Theme) application.Theme {
	switch theme {
	case config.ThemeLight:
		return application.Light
	case config.ThemeDark:
		return application.Dark
	default:
		return application.SystemDefault
	}
}

func themeBackground(theme config.Theme) application.RGBA {
	if theme == config.ThemeDark || (theme == config.ThemeSystem && systemDark()) {
		return application.RGBA{Red: 32, Green: 32, Blue: 32, Alpha: 255}
	}
	return application.RGBA{Red: 243, Green: 243, Blue: 243, Alpha: 255}
}

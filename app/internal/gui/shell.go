package gui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"icontext/internal/config"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type State string

const (
	OK       State = "ok"
	Degraded State = "degraded"
	Offline  State = "offline"
)

type TrayIcons struct {
	OK       []byte
	Degraded []byte
	Offline  []byte
}

type Options struct {
	Name        string
	Title       string
	Assets      fs.FS
	Services    []application.Service
	TrayIcons   TrayIcons
	StartHidden bool
	ThemeStore  ThemeStore
}

type shellWindow interface {
	Show() application.Window
	Hide() application.Window
	UnMinimise()
	Focus()
	IsVisible() bool
}

type shellTray interface {
	SetIcon([]byte) *application.SystemTray
	SetTooltip(string)
}

type Shell struct {
	app      *application.App
	window   shellWindow
	tray     shellTray
	icons    TrayIcons
	dispatch func(func())
}

func New(options Options) (*Shell, error) {
	if err := validateOptions(options); err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find executable: %w", err)
	}
	if options.Title == "" {
		options.Title = options.Name
	}
	shell := &Shell{
		icons:    options.TrayIcons.withDefaults(),
		dispatch: application.InvokeAsync,
	}
	themes := newThemeService(options.ThemeStore)
	theme, err := themes.GetTheme()
	if err != nil {
		return nil, err
	}
	services := append([]application.Service{}, options.Services...)
	services = append(services, application.NewService(themes))
	ready := make(chan struct{})
	identity := appIdentity(options.Name)
	shell.app = application.New(application.Options{
		Name:     options.Name,
		Services: services,
		Assets: application.AssetOptions{
			Handler:        application.BundledAssetFileServer(options.Assets),
			DisableLogging: true,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			WebviewUserDataPath: filepath.Join(
				filepath.Dir(executable), "data", "webview2", identity,
			),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "icontext." + identity,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				// A launch notification can arrive while the first window is being created.
				<-ready
				shell.Show()
			},
		},
	})
	mica := supportsMica()
	window := shell.app.Window.NewWithOptions(windowOptions(options, theme, mica))
	themes.apply = func(theme config.Theme) {
		shell.dispatch(func() { applyWindowTheme(window, theme, mica) })
	}
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		_, _ = themes.GetTheme()
	})
	shell.app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		_, _ = themes.GetTheme()
	})
	shell.window = window
	window.RegisterHook(events.Common.WindowClosing, shell.onClosing)
	tray := shell.app.SystemTray.New()
	shell.tray = tray
	tray.SetIcon(shell.icons.Offline)
	tray.SetTooltip(options.Name)
	tray.OnClick(shell.Show)
	menu := shell.app.NewMenu()
	menu.Add("\u6253\u5f00").OnClick(func(*application.Context) { shell.Show() })
	menu.Add("\u9000\u51fa").OnClick(func(*application.Context) { shell.app.Quit() })
	tray.SetMenu(menu)
	close(ready)
	return shell, nil
}

func windowOptions(options Options, theme config.Theme, mica bool) application.WebviewWindowOptions {
	background := application.BackgroundTypeSolid
	if mica {
		background = application.BackgroundTypeTranslucent
	}
	return application.WebviewWindowOptions{
		Name: options.Name, Title: options.Title,
		Width: 1180, Height: 760, MinWidth: 960, MinHeight: 640,
		URL: "/", Hidden: options.StartHidden,
		BackgroundType: background, BackgroundColour: themeBackground(theme),
		Windows: application.WindowsWindow{BackdropType: application.Mica, Theme: windowTheme(theme)},
	}
}

func (s *Shell) Run() error {
	return s.app.Run()
}

func (s *Shell) Show() {
	s.dispatch(func() {
		s.window.Show()
		s.window.UnMinimise()
		s.window.Focus()
	})
}

func (s *Shell) Visible() bool { return s.window.IsVisible() }

func (s *Shell) onClosing(event *application.WindowEvent) {
	event.Cancel()
	s.dispatch(func() { s.window.Hide() })
}

func (s *Shell) SetState(state State, tooltip string) error {
	icon, err := s.icons.forState(state)
	if err != nil {
		return err
	}
	s.dispatch(func() {
		s.tray.SetIcon(icon)
		s.tray.SetTooltip(tooltip)
	})
	return nil
}

func validateOptions(options Options) error {
	if strings.TrimSpace(options.Name) == "" {
		return errors.New("app name is required")
	}
	if options.Assets == nil {
		return errors.New("embedded assets are required")
	}
	info, err := fs.Stat(options.Assets, "index.html")
	if err != nil {
		return fmt.Errorf("find embedded index.html: %w", err)
	}
	if info.IsDir() {
		return errors.New("embedded index.html must be a file")
	}
	return nil
}

func appIdentity(name string) string {
	digest := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%x", digest[:16])
}

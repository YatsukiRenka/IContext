package gui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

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

const (
	defaultGracePeriod            = 15 * time.Second
	defaultRemovalInterval        = 10 * time.Millisecond
	defaultRemovalWarnAfter       = 5 * time.Second
	defaultRemovalBackoffInterval = 250 * time.Millisecond
)

type TrayIcons struct {
	OK       []byte
	Degraded []byte
	Offline  []byte
}

type Options struct {
	Name            string
	Title           string
	Assets          fs.FS
	Services        []application.Service
	TrayIcons       TrayIcons
	StartHidden     bool
	GracePeriod     time.Duration
	WarmStartHidden bool
	ThemeStore      ThemeStore
}

type shellWindow interface {
	ID() uint
	Show() application.Window
	Hide() application.Window
	UnMinimise()
	Focus()
	Close()
	ExecJS(string)
	IsVisible() bool
	NativeWindow() unsafe.Pointer
	SetBackgroundColour(application.RGBA) application.Window
}

type shellTray interface {
	SetIcon([]byte) *application.SystemTray
	SetTooltip(string)
}

type shellTimer interface {
	Stop() bool
}

type Shell struct {
	app     *application.App
	tray    shellTray
	icons   TrayIcons
	options Options
	themes  *ThemeService
	mica    bool

	gracePeriod            time.Duration
	removalInterval        time.Duration
	removalWarnAfter       time.Duration
	removalBackoffInterval time.Duration

	createWindow   func(application.WebviewWindowOptions) shellWindow
	windowExists   func(uint) bool
	validateNative func(shellWindow) bool
	afterFunc      func(time.Duration, func()) shellTimer
	dispatch       func(func())
	quitApp        func()
	applyTheme     func(shellWindow, config.Theme, bool)
	now            func() time.Time
	logDiag        func(string)

	mu                       sync.Mutex
	state                    windowState
	window                   shellWindow
	windowID                 uint
	creatingWindowID         uint
	generation               uint64
	graceTimer               shellTimer
	graceGen                 uint64
	removalTimer             shellTimer
	removalGen               uint64
	removalStartedAt         time.Time
	removalWarned            bool
	removalBackedOff         bool
	started                  bool
	pendingOpen              bool
	probeEligible            bool
	pendingProbeReclaim      bool
	runtimeReadyDuringCreate bool
	awaitingRuntimeReady     bool
	visSeq                   uint64
	shuttingDown             bool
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
	themes := newThemeService(options.ThemeStore)
	if _, err := themes.currentTheme(); err != nil {
		return nil, err
	}
	shell := &Shell{
		options:                options,
		icons:                  options.TrayIcons.withDefaults(),
		themes:                 themes,
		mica:                   supportsMica(),
		gracePeriod:            effectiveGracePeriod(options.GracePeriod),
		removalInterval:        defaultRemovalInterval,
		removalWarnAfter:       defaultRemovalWarnAfter,
		removalBackoffInterval: defaultRemovalBackoffInterval,
		afterFunc:              defaultAfterFunc,
		dispatch:               application.InvokeAsync,
		validateNative:         defaultValidateNative,
		applyTheme:             applyWindowTheme,
		now:                    time.Now,
	}
	services := append([]application.Service{}, options.Services...)
	services = append(services, application.NewService(themes))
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
				shell.Show()
			},
		},
	})
	shell.wireAppCallbacks()
	themes.apply = shell.applyThemeToCurrent
	tray := shell.app.SystemTray.New()
	shell.tray = tray
	tray.SetIcon(shell.icons.Offline)
	tray.SetTooltip(options.Name)
	tray.OnClick(shell.Show)
	menu := shell.app.NewMenu()
	menu.Add("\u6253\u5f00").OnClick(func(*application.Context) { shell.Show() })
	menu.Add("\u9000\u51fa").OnClick(func(*application.Context) { shell.Quit() })
	tray.SetMenu(menu)
	return shell, nil
}

func (s *Shell) wireAppCallbacks() {
	s.createWindow = func(opts application.WebviewWindowOptions) shellWindow {
		window := s.app.Window.NewWithOptions(opts)
		if window == nil {
			return nil
		}
		return window
	}
	s.windowExists = func(id uint) bool {
		_, exists := s.app.Window.GetByID(id)
		return exists
	}
	s.quitApp = s.app.Quit
	s.logDiag = func(message string) {
		if s.app.Logger != nil {
			s.app.Logger.Error(message)
		}
	}
	s.app.Window.OnCreate(s.onWindowCreated)
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		s.onApplicationStarted()
	})
	s.app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		s.onThemeChanged()
	})
	s.app.OnShutdown(s.markShuttingDown)
}

func windowOptions(options Options, theme config.Theme, mica bool) application.WebviewWindowOptions {
	return windowOptionsFor(options, theme, mica, options.StartHidden, options.StartHidden && options.WarmStartHidden)
}

func windowOptionsFor(options Options, theme config.Theme, mica, hidden, isProbe bool) application.WebviewWindowOptions {
	background := application.BackgroundTypeSolid
	if mica {
		background = application.BackgroundTypeTranslucent
	}
	pageURL := "/"
	if isProbe {
		pageURL = "/?probe=1"
	}
	return application.WebviewWindowOptions{
		Name: options.Name, Title: options.Title,
		Width: 1180, Height: 760, MinWidth: 960, MinHeight: 640,
		URL: pageURL, Hidden: hidden,
		BackgroundType: background, BackgroundColour: themeBackground(theme),
		Windows: application.WindowsWindow{BackdropType: application.Mica, Theme: windowTheme(theme)},
	}
}

func (s *Shell) Run() error {
	return s.app.Run()
}

func (s *Shell) SetState(state State, tooltip string) error {
	icon, err := s.icons.forState(state)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		return nil
	}
	tray := s.tray
	s.mu.Unlock()
	if tray == nil {
		return nil
	}
	s.dispatch(func() {
		if s.isShuttingDown() {
			return
		}
		tray.SetIcon(icon)
		tray.SetTooltip(tooltip)
	})
	return nil
}

func effectiveGracePeriod(duration time.Duration) time.Duration {
	if duration > 0 {
		return duration
	}
	return defaultGracePeriod
}

func defaultAfterFunc(duration time.Duration, fn func()) shellTimer {
	return time.AfterFunc(duration, fn)
}

func defaultValidateNative(window shellWindow) bool {
	if window == nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return window.NativeWindow() != nil
	}
	return true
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

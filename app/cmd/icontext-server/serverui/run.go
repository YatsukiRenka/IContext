package serverui

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/gui"
	"icontext/internal/serverapp"
	"icontext/web/server"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const appName = "IContext Server"

var Version = appinfo.DisplayVersion()

type launchOptions struct {
	dataDir   string
	minimized bool
}

func Run(args []string, output io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	options, err := parseOptions(args, output, executable)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	return runGUI(options, executable, output)
}

func shellOptions(options launchOptions, service *Service) gui.Options {
	return gui.Options{
		Name: appName, Title: "IContext \u670d\u52a1\u7aef", Assets: server.Assets,
		Services: []application.Service{application.NewService(service)}, StartHidden: options.minimized,
		ThemeStore: config.NewServerThemeStore(options.dataDir),
	}
}

func runGUI(options launchOptions, executable string, output io.Writer) error {
	logPath := filepath.Join(options.dataDir, "logs", "server.log")
	desktop, err := newDesktop(executable)
	if err != nil {
		return err
	}
	service := newService(nil, desktop, log.New(io.Discard, "", 0), logPath, Version)
	shell, err := gui.New(shellOptions(options, service))
	if err != nil {
		return err
	}
	file, err := applog.Open(logPath, "server")
	if err != nil {
		return err
	}
	defer file.Close()
	if err := applog.Rotate(filepath.Join(filepath.Dir(logPath), "frp.log")); err != nil {
		return err
	}
	logger := newServerLogger(output, file)
	service.logger = logger
	// Acquire the shell single-instance guard before creating or loading the CA.
	core, err := serverapp.Open(options.dataDir, serverapp.Options{Log: func(message string) { logger.Print(message) }})
	if err != nil {
		return err
	}
	defer core.Stop()
	service.core = core
	service.rememberSecrets(core.Settings())
	service.tray = shell
	return shell.Run()
}

func newServerLogger(output, file io.Writer) *log.Logger {
	return log.New(io.MultiWriter(file, output), "", 0)
}

func parseOptions(args []string, output io.Writer, executable string) (launchOptions, error) {
	var options launchOptions
	var headless bool
	var timeout time.Duration
	flags := flag.NewFlagSet("icontext-server", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&options.dataDir, "data", filepath.Join(filepath.Dir(executable), "data"), "Portable data directory")
	flags.BoolVar(&options.minimized, "minimized", false, "Start hidden in the system tray")
	flags.BoolVar(&headless, "headless", false, "Run without a window")
	flags.DurationVar(&timeout, "timeout", 0, "Exit headless mode after this duration")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	if flags.NArg() != 0 {
		return options, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if timeout != 0 || headless {
		return options, errors.New("headless flags must use the headless entry point")
	}
	if options.dataDir == "" {
		return options, errors.New("data directory is required")
	}
	return options, nil
}

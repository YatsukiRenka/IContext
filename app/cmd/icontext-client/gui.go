package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/applog"
	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/folders"
	"icontext/internal/gui"
	"icontext/internal/indexer"
	"icontext/internal/mcpreg"
	"icontext/internal/update"
	"icontext/internal/winutil"
	"icontext/web/client"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const clientAppName = "IContext Client"
const clientTitle = "IContext \u5ba2\u6237\u7aef"

type guiOptions struct {
	dataDir       string
	minimized     bool
	updatedBuild  string
	failedBuild   string
	updateFailure string
	updateHealth  string
	updateToken   string
}

type trayController interface {
	SetState(gui.State, string) error
}

func runClientGUI(args []string, output io.Writer) error {
	options, err := parseGUIOptions(args, output)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if options.dataDir == "" {
		options.dataDir = filepath.Join(filepath.Dir(executable), "data")
	}
	if err := validateUpdateStartup(options, executable); err != nil {
		return err
	}
	return launchGUI(options, executable)
}

func clientShellOptions(options guiOptions, service *ClientService) gui.Options {
	warmProbe := options.minimized && options.updatedBuild != "" && options.updateHealth != "" && options.updateToken != ""
	return gui.Options{
		Name: clientAppName, Title: clientTitle, Assets: client.Assets,
		StartHidden: options.minimized, WarmStartHidden: warmProbe,
		ThemeStore: config.NewClientThemeStore(options.dataDir),
		Services: []application.Service{
			application.NewService(service),
			application.NewService(appinfo.NewStatusService(clientAppName, appinfo.DisplayVersion())),
		},
	}
}

func launchGUI(options guiOptions, executable string) error {
	release := func() {}
	if options.updatedBuild == "" && options.failedBuild == "" {
		var err error
		release, err = update.AcquireInstallGuard(executable)
		if errors.Is(err, update.ErrInstallActive) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	defer release()
	autostart, err := winutil.NewAutostart(clientAppName, winutil.WindowsRunKey{})
	if err != nil {
		return err
	}
	runner := mcpreg.CommandRunner{}
	var shell *gui.Shell
	service := newClientService(serviceOptions{
		mcp: mcpreg.New(runner), migration: commandMigration{runner: runner, selfPID: os.Getpid()},
		autostart: autostart, executable: executable, pickPairing: pickPairingFile,
		openData:    func() error { return application.Get().Browser.OpenFile(options.dataDir) },
		openInstall: func() error { return application.Get().Browser.OpenFile(filepath.Dir(executable)) },
		launchUpdate: func(manifest update.Manifest) error {
			if err := startUpdateHelper(executable, manifest, shell == nil || !shell.Visible(), options.dataDir); err != nil {
				return err
			}
			if shell != nil {
				shell.Quit()
			} else {
				application.InvokeAsync(application.Get().Quit)
			}
			return nil
		},
		readLogs: func() ([]string, error) {
			return tailLogFiles(filepath.Join(options.dataDir, "logs", "client.log"), filepath.Join(options.dataDir, "logs", "frp.log"))
		},
		readIndexLogs: func() ([]string, error) {
			return tailLogFile(filepath.Join(options.dataDir, "logs", "mcp-index.log"))
		},
	})
	shell, err = gui.New(clientShellOptions(options, service))
	if err != nil {
		return err
	}
	service.options.reclaimHiddenProbe = shell.ReclaimHiddenProbe
	log, err := openClientLog(filepath.Join(options.dataDir, "logs", "client.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	if options.updatedBuild == "" && options.failedBuild == "" {
		if err := update.CleanupLeftovers(executable); err != nil {
			log.Append("Update leftover cleanup: " + err.Error())
		}
	}
	release()
	if err := applog.Rotate(filepath.Join(options.dataDir, "logs", "frp.log")); err != nil {
		return err
	}
	core, err := clientapp.Open(options.dataDir, clientapp.Options{Log: log.Append})
	if err != nil {
		return err
	}
	defer core.Stop()
	service.options.core, service.options.log = core, log.Append
	if options.failedBuild != "" {
		if err := core.RecordUpdateResult(options.failedBuild, options.updateFailure, ""); err != nil {
			return err
		}
	}
	if options.updatedBuild != "" {
		service.updatedBuild = options.updatedBuild
	}
	service.updateToken, service.updateHealthFile = options.updateToken, options.updateHealth
	if failed := core.Settings().FailedUpdateBuild; failed != "" {
		service.showFailedBuild(failed)
	}
	service.rememberSecrets(core.Settings())
	service.options.indexer = indexer.New(indexer.Options{
		Settings: core.Settings, Ready: service.indexReadiness, Log: log.Append, KnownIndexed: service.serverIndexed,
		StderrLogPath: filepath.Join(options.dataDir, "logs", "mcp-index.log"), SaveIndexState: core.UpdateIndexState,
		SaveAutoRepairFailure: core.UpdateAutoRepairFailure,
	})
	service.options.folders = folders.New(folders.Options{Sources: service.folderSources})
	service.syncUpdateRepairHold()
	defer service.options.indexer.Close()
	service.tray = shell
	return shell.Run()
}

func parseGUIOptions(args []string, output io.Writer) (guiOptions, error) {
	var options guiOptions
	var headless bool
	var timeout time.Duration
	flags := flag.NewFlagSet("icontext-client", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.BoolVar(&options.minimized, "minimized", false, "Start hidden in the system tray")
	flags.StringVar(&options.dataDir, "data", "", "Portable data directory (default: data beside the executable)")
	flags.BoolVar(&headless, "headless", false, "Run without a window")
	flags.DurationVar(&timeout, "timeout", 0, "Headless timeout")
	flags.StringVar(&options.updatedBuild, "updated-build", "", "Build installed by update helper")
	flags.StringVar(&options.failedBuild, "failed-update", "", "Build that failed health verification")
	flags.StringVar(&options.updateFailure, "update-failure", "", "Reason the updated build failed")
	flags.StringVar(&options.updateHealth, "update-health", "", "Update helper health signal path")
	flags.StringVar(&options.updateToken, "update-token", "", "Update helper health token")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	if flags.NArg() != 0 {
		return options, fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	if timeout != 0 || headless {
		return options, errors.New("timeout requires -headless")
	}
	return options, nil
}

func (service *ClientService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	service.events.Change("app", "started", "Client GUI started")
	service.start(ctx)
	service.workers.Add(1)
	go service.trackTray()
	return nil
}

func (service *ClientService) ServiceShutdown() error {
	service.stop()
	service.events.Change("app", "stopped", "Client GUI stopped")
	return nil
}

func (service *ClientService) trackTray() {
	defer service.workers.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	previous := ""
	for {
		status := service.trayStatus()
		if status.tray != previous && service.tray != nil {
			service.tray.SetState(gui.State(status.tray), trayTooltip(status))
			previous = status.tray
		}
		select {
		case <-service.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func trayTooltip(status traySnapshot) string {
	state := "\u672a\u8fde\u63a5"
	if status.path == "lan" {
		state = "\u5df2\u8fde\u63a5\u00b7\u5c40\u57df\u7f51"
	} else if status.path == "relay" {
		state = "\u5df2\u8fde\u63a5\u00b7\u4e2d\u8f6c"
	} else if status.connecting {
		state = "\u6b63\u5728\u8fde\u63a5"
	}
	return clientTitle + " - " + state
}

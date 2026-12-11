package clientapp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/discovery"
	"icontext/internal/metrics"
	"icontext/internal/pairing"
	"icontext/internal/pathsel"
	"icontext/internal/relay"
	"icontext/internal/tunnel"
	"icontext/internal/update"
)

type Options struct {
	Protector        config.Protector
	Listen           func(network, address string) (net.Listener, error)
	Discover         func(context.Context, string, int) []netip.AddrPort
	NewNetworkSource func() (pathsel.NetworkChangeSource, error)
	Log              func(string)
}

type App struct {
	mu             sync.Mutex
	dataDir        string
	options        Options
	settings       config.Client
	run            *runtime
	parent         context.Context
	events         *applog.Recorder
	onPath         func(pathsel.Status)
	sessionChanges chan struct{}
	metrics        *metrics.Client
	metricsSession *tunnel.Session
	rttSamplesMS   []float64
}

type ListenerStatus struct {
	Port      int    `json:"port"`
	Enabled   bool   `json:"enabled"`
	Listening bool   `json:"listening"`
	LastError string `json:"last_error"`
}

type PathStatus struct {
	Address   string `json:"address"`
	LastError string `json:"last_error"`
}

type Status struct {
	Running      bool                      `json:"running"`
	Paired       bool                      `json:"paired"`
	Connecting   bool                      `json:"connecting"`
	ServerID     string                    `json:"server_id"`
	Connection   pathsel.Status            `json:"connection"`
	RTTSamplesMS []float64                 `json:"rtt_samples_ms"`
	LAN          PathStatus                `json:"lan"`
	RelayPath    PathStatus                `json:"relay_path"`
	Relay        relay.Status              `json:"relay"`
	Listeners    map[string]ListenerStatus `json:"listeners"`
	LastError    string                    `json:"last_error"`
}

func Open(dataDir string, options Options) (*App, error) {
	if dataDir == "" {
		return nil, errors.New("clientapp: data directory is required")
	}
	options = defaults(options)
	settings, err := config.LoadClient(dataDir, options.Protector)
	if err != nil {
		return nil, err
	}
	if err := validate(settings); err != nil {
		return nil, err
	}
	for _, name := range []string{"pki", "logs"} {
		if err := os.MkdirAll(filepath.Join(dataDir, name), 0700); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, "client.json")); errors.Is(err, os.ErrNotExist) {
		if err := config.SaveClient(dataDir, settings, options.Protector); err != nil {
			return nil, err
		}
	}
	app := &App{dataDir: dataDir, options: options, settings: settings, events: applog.NewRecorder(options.Log), sessionChanges: make(chan struct{}, 1)}
	app.rememberSecrets(settings)
	app.onPath = app.observeSessions(pathTransitions(app.events))
	return app, nil
}

func defaults(options Options) Options {
	if options.Protector == nil {
		options.Protector = config.DPAPIProtector{}
	}
	if options.Listen == nil {
		options.Listen = net.Listen
	}
	if options.NewNetworkSource == nil {
		options.NewNetworkSource = pathsel.NewNetworkChangeSource
	}
	if options.Discover == nil {
		options.Discover = func(ctx context.Context, id string, port int) []netip.AddrPort {
			return discovery.Probe(ctx, id, port, 100*time.Millisecond)
		}
	}
	return options
}

func (app *App) Settings() config.Client {
	app.mu.Lock()
	defer app.mu.Unlock()
	return config.CloneClient(app.settings)
}

func (app *App) Start(ctx context.Context) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if app.run != nil && app.run.ctx.Err() == nil {
		return nil
	}
	app.stop()
	app.onPath(pathsel.Status{Path: pathsel.PathOffline})
	run, err := app.start(ctx, app.settings)
	if err != nil {
		app.events.Change("start/error", err.Error(), "client start failed: "+err.Error())
		return err
	}
	app.events.Change("start/error", "", "")
	app.run, app.parent = run, ctx
	return nil
}

func (app *App) Stop() {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.stop()
	app.parent = nil
}

func (app *App) stop() {
	if app.run != nil {
		app.run.Close()
		app.run = nil
	}
}

func (app *App) UpdateSettings(next config.Client) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	next.ServerID, next.CACertPEM = app.settings.ServerID, app.settings.CACertPEM
	next.ClientCertPEM, next.ClientKeyPEM = app.settings.ClientCertPEM, app.settings.ClientKeyPEM
	// Index history and the picker location are owned by their dedicated methods.
	next.CompletedIndexes = app.settings.CompletedIndexes
	next.IncompleteIndexes = app.settings.IncompleteIndexes
	next.AutoRepairFailures = app.settings.AutoRepairFailures
	return app.update(next, false)
}

func (app *App) ImportPairing(data []byte) error {
	imported, err := pairing.Import(data)
	if err != nil {
		return err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	imported.Listeners = app.settings.Listeners
	imported.VisitorPort = app.settings.VisitorPort
	imported.ManualLANAddresses = app.settings.ManualLANAddresses
	imported.Autostart = app.settings.Autostart
	imported.LastFolder = app.settings.LastFolder
	imported.Theme = app.settings.Theme
	imported.Language = app.settings.Language
	imported.CompletedIndexes = app.settings.CompletedIndexes
	imported.IncompleteIndexes = app.settings.IncompleteIndexes
	imported.AutoRepairEnabled = app.settings.AutoRepairEnabled
	imported.AutoRepairFailures = app.settings.AutoRepairFailures
	if err := app.update(imported, true); err != nil {
		return err
	}
	app.events.Print("pairing imported; delete the transfer file after import")
	return nil
}

func (app *App) update(next config.Client, reset bool) error {
	next = config.CloneClient(next)
	app.rememberSecrets(next)
	if err := validate(next); err != nil {
		return err
	}
	if reflect.DeepEqual(next, app.settings) {
		return nil
	}
	if err := config.SaveClient(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	previous := app.settings
	active := app.run != nil && app.run.ctx.Err() == nil
	if active && !reset {
		return app.updateRunning(previous, next)
	}
	app.stop()
	app.settings = next
	if !active {
		app.events.Print("client settings saved")
		return nil
	}
	run, err := app.start(app.parent, next)
	if err == nil {
		app.run = run
		app.events.Print("client settings saved")
		return nil
	}
	app.settings = previous
	persistErr := config.SaveClient(app.dataDir, previous, app.options.Protector)
	rollback, errRollback := app.start(app.parent, previous)
	app.run = rollback
	return errors.Join(err, persistErr, errRollback)
}

func (app *App) Status() Status {
	app.mu.Lock()
	defer app.mu.Unlock()
	status := Status{ServerID: app.settings.ServerID, Paired: app.settings.ServerID != "", Connection: pathsel.Status{Path: pathsel.PathOffline}, Listeners: make(map[string]ListenerStatus)}
	for name, listener := range app.settings.Listeners {
		status.Listeners[name] = ListenerStatus{Port: listener.Port, Enabled: listener.Enabled}
	}
	if !status.Paired {
		status.LastError = "clientapp: pairing is required"
	}
	if app.run != nil {
		app.run.status(&status)
	}
	status.RTTSamplesMS = app.sampleRTT(status.Connection)
	return status
}

func (app *App) CheckUpdate(ctx context.Context, currentBuild string) (update.Manifest, bool, error) {
	app.mu.Lock()
	run := app.run
	if run == nil || run.manager == nil || run.ctx.Err() != nil {
		app.mu.Unlock()
		return update.Manifest{}, false, pathsel.ErrOffline
	}
	session, err := run.manager.Current()
	app.mu.Unlock()
	if err != nil {
		return update.Manifest{}, false, err
	}
	return update.Check(ctx, session, currentBuild)
}

func (app *App) DownloadUpdate(ctx context.Context, currentBuild string, manifest update.Manifest, path string, progress update.Progress) error {
	app.mu.Lock()
	run := app.run
	if run == nil || run.manager == nil || run.ctx.Err() != nil {
		app.mu.Unlock()
		return pathsel.ErrOffline
	}
	session, err := run.manager.Current()
	app.mu.Unlock()
	if err != nil {
		return err
	}
	return update.Download(ctx, session, currentBuild, manifest, path, progress)
}

func (app *App) RecordUpdateResult(failedBuild, reason, updatedBuild string) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	next := config.CloneClient(app.settings)
	next.FailedUpdateBuild, next.FailedUpdateError, next.UpdatedBuildID = failedBuild, reason, updatedBuild
	if err := config.SaveClient(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	app.settings = next
	return nil
}

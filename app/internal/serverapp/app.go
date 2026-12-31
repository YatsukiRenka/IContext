package serverapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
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
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/relay"
	"icontext/internal/tunnel"
)

type Responder interface{ Close() error }

type Options struct {
	Protector        config.Protector
	Listen           func(network, address string) (net.Listener, error)
	NewResponder     func(serverID string, gatewayPort int, address string) (Responder, error)
	Log              func(string)
	ClientUpdatePath string
}

type App struct {
	mu                    sync.Mutex
	dataDir               string
	options               Options
	settings              config.Server
	ca                    *pki.Identity
	clients               *registry.Registry
	run                   *runtime
	parent                context.Context
	lastError             string
	events                *applog.Recorder
	onClient              func(tunnel.ClientSnapshot)
	healthClient          *http.Client
	lastSeenFlushInterval time.Duration
	metrics               *metrics.Client
	metricsAddress        string
}

type Status struct {
	Running        bool         `json:"running"`
	ServerID       string       `json:"server_id"`
	GatewayAddress string       `json:"gateway_address"`
	LANEnabled     bool         `json:"lan_enabled"`
	LANListening   bool         `json:"lan_listening"`
	Discovering    bool         `json:"discovering"`
	Relay          relay.Status `json:"relay"`
	Health         Health       `json:"health"`
	LastError      string       `json:"last_error"`
}

type Client struct {
	registry.Client
	Connection tunnel.ClientSnapshot `json:"connection"`
}

func Open(dataDir string, options Options) (*App, error) {
	if dataDir == "" {
		return nil, errors.New("serverapp: data directory is required")
	}
	options = defaults(options)
	if options.ClientUpdatePath == "" {
		executable, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("serverapp: find executable: %w", err)
		}
		options.ClientUpdatePath = filepath.Join(filepath.Dir(executable), "client", "icontext-client.exe")
	}
	settings, err := config.LoadServer(dataDir, options.Protector)
	if err != nil {
		return nil, err
	}
	if err := config.ValidateServer(settings); err != nil {
		return nil, err
	}
	ca, created, err := loadIdentity(&settings)
	if err != nil {
		return nil, err
	}
	if err := prepareData(dataDir); err != nil {
		return nil, err
	}
	if created {
		if err := config.SaveServer(dataDir, settings, options.Protector); err != nil {
			return nil, err
		}
	}
	clients, err := registry.Open(dataDir)
	if err != nil {
		return nil, err
	}
	app := &App{
		dataDir: dataDir, options: options, settings: settings, ca: ca, clients: clients,
		events: applog.NewRecorder(options.Log), healthClient: newHealthHTTPClient(),
	}
	app.rememberSecrets(settings)
	app.onClient = clientTransitions(app.events)
	return app, nil
}

func defaults(options Options) Options {
	if options.Protector == nil {
		options.Protector = config.DPAPIProtector{}
	}
	if options.Listen == nil {
		options.Listen = net.Listen
	}
	if options.NewResponder == nil {
		options.NewResponder = func(id string, port int, address string) (Responder, error) {
			return discovery.NewResponder(id, port, address)
		}
	}
	return options
}

func prepareData(dataDir string) error {
	for _, name := range []string{"pki", "logs"} {
		if err := os.MkdirAll(filepath.Join(dataDir, name), 0700); err != nil {
			return err
		}
	}
	return nil
}

func (app *App) Settings() config.Server {
	app.mu.Lock()
	defer app.mu.Unlock()
	return config.CloneServer(app.settings)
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
	run, err := app.start(ctx, app.settings)
	if err != nil {
		return err
	}
	app.run, app.parent = run, ctx
	app.lastError = ""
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
		app.run.mu.Lock()
		app.lastError = app.run.lastError
		if app.lastError == "" {
			app.lastError = app.run.lastSeenError
		}
		app.run.mu.Unlock()
		app.run = nil
	}
	if app.healthClient != nil {
		app.healthClient.CloseIdleConnections()
	}
	if app.metrics != nil {
		app.metrics.CloseIdleConnections()
	}
}

func (app *App) UpdateSettings(next config.Server) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	next = config.CloneServer(next)
	next.PKI = app.settings.PKI
	app.rememberSecrets(next)
	if err := config.ValidateServer(next); err != nil {
		return err
	}
	if reflect.DeepEqual(next, app.settings) {
		return nil
	}
	if err := config.SaveServer(app.dataDir, next, app.options.Protector); err != nil {
		return err
	}
	previous := app.settings
	active := app.run != nil && app.run.ctx.Err() == nil
	app.stop()
	app.settings = next
	if !active {
		app.events.Print("settings saved")
		return nil
	}
	run, err := app.start(app.parent, next)
	if err == nil {
		app.run = run
		app.events.Print("settings saved")
		return nil
	}
	app.settings = previous
	persistErr := config.SaveServer(app.dataDir, previous, app.options.Protector)
	rollback, errRollback := app.start(app.parent, previous)
	app.run = rollback
	return errors.Join(err, persistErr, errRollback)
}

func (app *App) Status() Status {
	app.mu.Lock()
	defer app.mu.Unlock()
	status := Status{ServerID: pki.ServerID(app.ca.Certificate), LANEnabled: app.settings.LANEnabled, LastError: app.lastError}
	if app.run != nil {
		app.run.status(&status)
	}
	return status
}

func (app *App) AddClient(name string) ([]byte, error) {
	app.mu.Lock()
	defer app.mu.Unlock()
	data, err := pairing.Export(pairing.ServerState{CA: app.ca, Clients: app.clients, Relay: app.settings.Relay, Milvus: app.settings.Milvus, Embedding: app.settings.Embedding, DiscoveryPort: app.settings.DiscoveryPort}, name)
	if err == nil {
		app.events.Print(fmt.Sprintf("client added name=%q", name))
	}
	return data, err
}

func (app *App) SetClientEnabled(fingerprint string, enabled bool) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	client, found := app.clients.Lookup(fingerprint)
	var err error
	event := "disabled"
	if enabled {
		event, err = "enabled", app.clients.Enable(fingerprint)
	} else {
		err = app.clients.Disable(fingerprint)
	}
	if err == nil && found && client.Enabled != enabled {
		app.events.Print(fmt.Sprintf("client %s name=%q", event, client.Name))
	}
	return err
}

func (app *App) RemoveClient(fingerprint string) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	client, found := app.clients.Lookup(fingerprint)
	err := app.clients.Remove(fingerprint)
	if err == nil && found {
		app.events.Print(fmt.Sprintf("client removed name=%q", client.Name))
	}
	return err
}

func (app *App) Clients() []Client {
	app.mu.Lock()
	defer app.mu.Unlock()
	connections := make(map[string]tunnel.ClientSnapshot)
	if app.run != nil {
		for _, connection := range app.run.gateway.Snapshot() {
			connections[connection.Fingerprint] = connection
		}
	}
	entries := app.clients.List()
	clients := make([]Client, 0, len(entries))
	for _, entry := range entries {
		connection := connections[entry.Fingerprint]
		if connection.LastSeen.After(entry.LastSeen) {
			entry.LastSeen = connection.LastSeen
		}
		clients = append(clients, Client{Client: entry, Connection: connection})
	}
	return clients
}

package clientapp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pathsel"
	"icontext/internal/pki"
	"icontext/internal/relay"
	"icontext/internal/tunnel"
)

type localForwarder struct {
	listener  net.Listener
	forwarder *tunnel.Forwarder
	done      chan struct{}
}

type pathManager interface {
	tunnel.SessionSource
	Status() pathsel.Status
	UpdateCandidates(pathsel.Candidates)
	Close() error
}

type clientRelay interface {
	Start(context.Context) error
	Stop()
	Status() relay.Status
	UpdateConfig(config.Relay, int) error
}

type runtime struct {
	ctx        context.Context
	cancel     context.CancelFunc
	relay      clientRelay
	manager    pathManager
	network    pathsel.NetworkChangeSource
	changes    chan struct{}
	forwarders map[string]*localForwarder
	lifecycle  sync.Mutex
	workers    sync.WaitGroup
	closeOnce  sync.Once
	mu         sync.Mutex
	listeners  map[string]ListenerStatus
	lastError  string
	dialing    int
	lanPath    PathStatus
	relayPath  PathStatus
	events     *applog.Recorder
}

func (app *App) start(ctx context.Context, settings config.Client) (*runtime, error) {
	ctx, cancel := context.WithCancel(ctx)
	run := &runtime{ctx: ctx, cancel: cancel, changes: make(chan struct{}, 1), listeners: make(map[string]ListenerStatus), forwarders: make(map[string]*localForwarder), events: app.events}
	if settings.ServerID != "" {
		if err := app.startServices(run, settings); err != nil {
			run.Close()
			return nil, err
		}
	}
	context.AfterFunc(ctx, run.Close)
	return run, nil
}

func (app *App) startServices(run *runtime, settings config.Client) error {
	var err error
	relayClient, err := relay.NewClient(app.dataDir, settings.Relay, settings.VisitorPort)
	if err != nil {
		return err
	}
	run.relay = relayClient
	relayClient.SetStatusListener(relay.LogTransitions(run.events))
	if err := run.relay.Start(run.ctx); err != nil {
		return err
	}
	run.network, err = app.options.NewNetworkSource()
	if err != nil {
		return err
	}
	if err := app.startManager(run, settings); err != nil {
		return err
	}
	if err := app.startForwarders(run, settings); err != nil {
		return err
	}
	run.workers.Add(1)
	go run.monitor()
	return nil
}

func (app *App) startManager(run *runtime, settings config.Client) error {
	tlsConfig, err := pki.ClientTLSConfig([]byte(settings.CACertPEM), []byte(settings.ClientCertPEM), []byte(settings.ClientKeyPEM))
	if err != nil {
		return err
	}
	candidates := app.candidates(run, settings)
	run.manager, err = pathsel.NewManager(run.ctx, pathsel.Options{
		TLSConfig: tlsConfig, ManualLANAddresses: candidates.ManualLANAddresses, RelayAddress: candidates.RelayAddress,
		NetworkChanges: run.changes, Dial: candidates.Dial, OnChange: app.onPath, Discover: candidates.Discover,
	})
	return err
}

func (app *App) candidates(run *runtime, settings config.Client) pathsel.Candidates {
	relayAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(settings.VisitorPort))
	return pathsel.Candidates{
		ManualLANAddresses: append([]string{}, settings.ManualLANAddresses...), RelayAddress: relayAddress,
		Discover: func(ctx context.Context) []netip.AddrPort {
			return app.options.Discover(ctx, settings.ServerID, settings.DiscoveryPort)
		},
		Dial: func(ctx context.Context, address string, tlsConfig *tls.Config) (*tunnel.Session, error) {
			if address == relayAddress && !settings.Relay.Enabled {
				return nil, errors.New("clientapp: relay is disabled")
			}
			return run.observeDial(address, address == relayAddress, func() (*tunnel.Session, error) {
				return tunnel.Dial(ctx, address, tlsConfig)
			})
		},
	}
}

func (app *App) startForwarders(run *runtime, settings config.Client) error {
	names := make([]string, 0, len(settings.Listeners))
	for name := range settings.Listeners {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := app.startForwarder(run, name, settings.Listeners[name]); err != nil {
			return err
		}
	}
	return nil
}

func (app *App) startForwarder(run *runtime, name string, settings config.Listener) error {
	if !settings.Enabled {
		run.mu.Lock()
		run.listeners[name] = ListenerStatus{Port: settings.Port}
		run.logListener(name, run.listeners[name])
		run.mu.Unlock()
		return nil
	}
	forwarder, err := tunnel.NewForwarder(name, run.manager)
	if err != nil {
		return err
	}
	listener, err := app.options.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(settings.Port)))
	if err != nil {
		forwarder.Close()
		run.logListener(name, ListenerStatus{Port: settings.Port, Enabled: true, LastError: err.Error()})
		return fmt.Errorf("clientapp: listen %s on port %d: %w", name, settings.Port, err)
	}
	local := &localForwarder{listener: listener, forwarder: forwarder, done: make(chan struct{})}
	run.forwarders[name] = local
	run.mu.Lock()
	run.listeners[name] = ListenerStatus{Port: settings.Port, Enabled: true, Listening: true}
	run.logListener(name, run.listeners[name])
	run.mu.Unlock()
	run.workers.Add(1)
	go run.serve(name, local)
	return nil
}

func (run *runtime) serve(name string, local *localForwarder) {
	defer run.workers.Done()
	defer close(local.done)
	err := local.forwarder.Serve(local.listener)
	run.mu.Lock()
	defer run.mu.Unlock()
	state := run.listeners[name]
	state.Listening = false
	if err != nil && run.ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
		state.LastError = err.Error()
		run.lastError = err.Error()
	}
	run.listeners[name] = state
	run.logListener(name, state)
}

func (run *runtime) monitor() {
	defer run.workers.Done()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	changes := run.network.Changes()
	loggedIn := false
	for {
		select {
		case <-run.ctx.Done():
			return
		case _, open := <-changes:
			if !open {
				changes = nil
			}
			run.notify()
		case <-ticker.C:
			status := run.relay.Status()
			ready := status.Running && status.LoginKnown && status.LoggedIn
			if ready && !loggedIn {
				run.notify()
			}
			loggedIn = ready
		}
	}
}

func (run *runtime) notify() {
	select {
	case run.changes <- struct{}{}:
	default:
	}
}

func (run *runtime) Close() {
	run.closeOnce.Do(func() {
		run.lifecycle.Lock()
		defer run.lifecycle.Unlock()
		run.cancel()
		for _, local := range run.forwarders {
			local.listener.Close()
			local.forwarder.Close()
		}
		if run.manager != nil {
			run.manager.Close()
		}
		if run.relay != nil {
			run.relay.Stop()
		}
		if run.network != nil {
			run.network.Close()
		}
		run.workers.Wait()
	})
}

func (run *runtime) status(status *Status) {
	run.mu.Lock()
	defer run.mu.Unlock()
	status.Running = run.ctx.Err() == nil
	status.Connecting = status.Running && run.dialing > 0
	status.LAN, status.RelayPath = run.lanPath, run.relayPath
	if run.manager != nil {
		status.Connection = run.manager.Status()
	}
	if run.relay != nil {
		status.Relay = run.relay.Status()
	}
	for name, listener := range run.listeners {
		listener.Listening = listener.Listening && status.Running
		status.Listeners[name] = listener
	}
	if run.lastError != "" {
		status.LastError = run.lastError
	}
}

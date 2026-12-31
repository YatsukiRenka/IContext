package serverapp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/relay"
	"icontext/internal/tunnel"
	"icontext/internal/updateproto"
)

const (
	healthPollInterval    = 5 * time.Second
	lastSeenFlushInterval = 60 * time.Second
)

type runtime struct {
	ctx           context.Context
	cancel        context.CancelFunc
	settings      config.Server
	listener      net.Listener
	gateway       *tunnel.Gateway
	clients       *registry.Registry
	healthClient  *http.Client
	responder     Responder
	relay         *relay.ServerRelay
	serveDone     chan struct{}
	flushSignals  chan struct{}
	flushInterval time.Duration
	workers       sync.WaitGroup
	closeOnce     sync.Once
	mu            sync.Mutex
	health        Health
	lastError     string
	lastSeenError string
	events        *applog.Recorder
}

func (app *App) start(ctx context.Context, settings config.Server) (*runtime, error) {
	host := "127.0.0.1"
	if settings.LANEnabled {
		host = "0.0.0.0"
	}
	listener, err := app.options.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(settings.GatewayPort)))
	if err != nil {
		return nil, err
	}
	gateway, err := tunnel.NewGateway(settings, app.clients)
	if err != nil {
		listener.Close()
		return nil, err
	}
	interval := app.lastSeenFlushInterval
	if interval <= 0 {
		interval = lastSeenFlushInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	run := &runtime{
		ctx: ctx, cancel: cancel, settings: settings, listener: listener, gateway: gateway,
		clients: app.clients, healthClient: app.healthClient, serveDone: make(chan struct{}),
		flushSignals: make(chan struct{}, 1), flushInterval: interval, events: app.events,
	}
	gateway.SetClientListener(run.clientListener(app.onClient))
	gateway.SetUpdateBundle(updateproto.NewBundle(app.options.ClientUpdatePath, appinfo.BuildID))
	gateway.SetBuildListener(updateChecks(app.events))
	run.logLAN(true)
	go run.serve()
	if err := app.startServices(run); err != nil {
		run.Close()
		return nil, err
	}
	run.workers.Add(2)
	go run.checkHealth()
	go run.lastSeenLoop()
	context.AfterFunc(ctx, run.Close)
	return run, nil
}

func (app *App) startServices(run *runtime) error {
	var err error
	if run.settings.LANEnabled {
		address := net.JoinHostPort("0.0.0.0", strconv.Itoa(run.settings.DiscoveryPort))
		run.responder, err = app.options.NewResponder(pki.ServerID(app.ca.Certificate), run.settings.GatewayPort, address)
		if err != nil {
			return err
		}
	}
	run.relay, err = relay.NewServer(app.dataDir, run.settings.Relay, run.settings.GatewayPort)
	if err != nil {
		return err
	}
	run.relay.SetStatusListener(relay.LogTransitions(run.events))
	return run.relay.Start(run.ctx)
}

func (run *runtime) serve() {
	defer close(run.serveDone)
	err := run.gateway.Serve(run.listener)
	if err != nil && run.ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
		run.mu.Lock()
		run.lastError = err.Error()
		run.mu.Unlock()
		run.cancel()
	}
}

func (run *runtime) Close() {
	run.closeOnce.Do(func() {
		run.cancel()
		if run.responder != nil {
			run.responder.Close()
		}
		if run.relay != nil {
			run.relay.Stop()
		}
		run.listener.Close()
		run.logLAN(false)
		run.gateway.Close()
		<-run.serveDone
		run.workers.Wait()
		run.sampleLastSeen()
		run.flushLastSeen()
		if run.healthClient != nil {
			run.healthClient.CloseIdleConnections()
		}
	})
}

func (run *runtime) status(status *Status) {
	run.mu.Lock()
	defer run.mu.Unlock()
	status.Running = run.ctx.Err() == nil
	status.GatewayAddress = run.listener.Addr().String()
	status.LANListening = status.Running && run.settings.LANEnabled
	status.Discovering = status.Running && run.responder != nil
	status.Relay = run.relay.Status()
	status.Health, status.LastError = run.health, run.lastError
	if status.LastError == "" {
		status.LastError = run.lastSeenError
	}
}

func (run *runtime) checkHealth() {
	defer run.workers.Done()
	ticker := time.NewTicker(healthPollInterval)
	defer ticker.Stop()
	for {
		health := checkHealth(run.ctx, run.healthClient, run.settings)
		if run.ctx.Err() != nil {
			return
		}
		run.mu.Lock()
		run.health = health
		run.mu.Unlock()
		run.logHealth(health)
		run.sampleLastSeen()
		select {
		case <-run.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (run *runtime) lastSeenLoop() {
	defer run.workers.Done()
	ticker := time.NewTicker(run.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-run.ctx.Done():
			return
		case <-ticker.C:
			run.sampleLastSeen()
			run.flushLastSeen()
		case <-run.flushSignals:
			run.flushLastSeen()
		}
	}
}

// Listener holds only runtime-owned references; App.Stop holds app.mu while closing.
func (run *runtime) clientListener(onClient func(tunnel.ClientSnapshot)) func(tunnel.ClientSnapshot) {
	return func(client tunnel.ClientSnapshot) {
		if onClient != nil {
			onClient(client)
		}
		run.touchLastSeen(client.Fingerprint, client.LastSeen)
		if !client.Connected {
			run.requestLastSeenFlush()
		}
	}
}

func (run *runtime) requestLastSeenFlush() {
	select {
	case run.flushSignals <- struct{}{}:
	default:
	}
}

func (run *runtime) sampleLastSeen() {
	for _, client := range run.gateway.Snapshot() {
		run.touchLastSeen(client.Fingerprint, client.LastSeen)
	}
}

func (run *runtime) touchLastSeen(fingerprint string, seen time.Time) {
	if seen.IsZero() {
		return
	}
	err := run.clients.TouchLastSeen(fingerprint, seen)
	if err != nil && !errors.Is(err, registry.ErrNotFound) {
		run.recordLastSeenError("update", err)
	}
}

func (run *runtime) flushLastSeen() {
	if err := run.clients.FlushLastSeen(); err != nil {
		run.recordLastSeenError("flush", err)
		return
	}
	run.mu.Lock()
	run.lastSeenError = ""
	run.mu.Unlock()
	run.events.Change("registry/last_seen", "", "")
}

func (run *runtime) recordLastSeenError(action string, err error) {
	message := err.Error()
	run.mu.Lock()
	run.lastSeenError = message
	run.mu.Unlock()
	run.events.Change("registry/last_seen", message, "last seen "+action+" failed: "+message)
}

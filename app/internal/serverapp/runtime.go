package serverapp

import (
	"context"
	"errors"
	"net"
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

type runtime struct {
	ctx       context.Context
	cancel    context.CancelFunc
	settings  config.Server
	listener  net.Listener
	gateway   *tunnel.Gateway
	clients   *registry.Registry
	responder Responder
	relay     *relay.ServerRelay
	serveDone chan struct{}
	workers   sync.WaitGroup
	closeOnce sync.Once
	mu        sync.Mutex
	health    Health
	lastError string
	events    *applog.Recorder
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
	gateway.SetClientListener(app.onClient)
	gateway.SetUpdateBundle(updateproto.NewBundle(app.options.ClientUpdatePath, appinfo.BuildID))
	gateway.SetBuildListener(updateChecks(app.events))
	ctx, cancel := context.WithCancel(ctx)
	run := &runtime{ctx: ctx, cancel: cancel, settings: settings, listener: listener, gateway: gateway, clients: app.clients, serveDone: make(chan struct{}), events: app.events}
	run.logLAN(true)
	go run.serve()
	if err := app.startServices(run); err != nil {
		run.Close()
		return nil, err
	}
	run.workers.Add(1)
	go run.checkHealth()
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
		run.persistLastSeen()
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
}

func (run *runtime) checkHealth() {
	defer run.workers.Done()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		health := checkHealth(run.ctx, run.settings)
		if run.ctx.Err() != nil {
			return
		}
		run.mu.Lock()
		run.health = health
		run.mu.Unlock()
		run.logHealth(health)
		run.persistLastSeen()
		select {
		case <-run.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (run *runtime) persistLastSeen() {
	for _, client := range run.gateway.Snapshot() {
		err := run.clients.TouchLastSeen(client.Fingerprint, client.LastSeen)
		if err != nil && !errors.Is(err, registry.ErrNotFound) {
			run.mu.Lock()
			run.lastError = err.Error()
			run.mu.Unlock()
		}
	}
}

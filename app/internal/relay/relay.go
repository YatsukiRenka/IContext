package relay

import (
	"context"
	"fmt"
	"sync"

	"github.com/fatedier/frp/client"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/util/xlog"

	"icontext/internal/config"
)

type Status struct {
	Running    bool   `json:"running"`
	LoggedIn   bool   `json:"logged_in"`
	LoginKnown bool   `json:"login_known"`
	LastError  string `json:"last_error"`
}

type ServerRelay struct{ *service }
type ClientRelay struct{ *service }

type service struct {
	mu       sync.Mutex
	dataDir  string
	settings settings
	parent   context.Context
	run      *run
	last     Status
	listener func(Status)
}

type run struct {
	mu          sync.RWMutex
	connectorID uint64
	status      Status
	settings    settings
	service     *client.Service
	cancel      context.CancelFunc
	done        chan struct{}
	listener    func(Status)
}

// The listener must not call back into the relay.
func (service *service) SetStatusListener(listener func(Status)) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.listener = listener
	if service.run != nil {
		service.run.mu.Lock()
		service.run.listener = listener
		service.run.mu.Unlock()
	}
}

func (run *run) notify() {
	if run.listener != nil {
		run.listener(run.status)
	}
}

func NewServer(dataDir string, relay config.Relay, gatewayPort int) (*ServerRelay, error) {
	service, err := newService(dataDir, settings{relay: relay, port: gatewayPort})
	if err != nil {
		return nil, err
	}
	return &ServerRelay{service}, nil
}

func NewClient(dataDir string, relay config.Relay, visitorPort int) (*ClientRelay, error) {
	service, err := newService(dataDir, settings{relay: relay, port: visitorPort, visitor: true})
	if err != nil {
		return nil, err
	}
	return &ClientRelay{service}, nil
}

func newService(dataDir string, settings settings) (*service, error) {
	if settings.relay.Enabled {
		if _, _, err := buildConfig(dataDir, settings); err != nil {
			return nil, err
		}
	}
	return &service{dataDir: dataDir, settings: settings}, nil
}

func (service *service) Start(ctx context.Context) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if service.run != nil && service.run.snapshot().Running {
		return nil
	}
	service.stop()
	service.parent = ctx
	return service.start()
}

func (service *service) start() error {
	if !service.settings.relay.Enabled {
		service.last = Status{}
		return nil
	}
	common, aggregator, err := buildConfig(service.dataDir, service.settings)
	if err != nil {
		return err
	}
	run := &run{settings: service.settings, status: Status{Running: true}, done: make(chan struct{}), listener: service.listener}
	ctx, cancel := context.WithCancel(service.parent)
	run.cancel = cancel
	marker, release, err := relayLogs.register(common.Log.To, run)
	if err != nil {
		cancel()
		return err
	}
	options := client.ServiceOptions{
		Common: common, ConfigSourceAggregator: aggregator,
		ConnectorCreator: run.connector,
	}
	run.service, err = client.NewService(options)
	if err != nil {
		cancel()
		release()
		return err
	}
	service.run = run
	run.notify()
	ctx = xlog.NewContext(ctx, xlog.New().AppendPrefix(marker))
	go run.serve(ctx, release)
	return nil
}

func (run *run) serve(ctx context.Context, release func()) {
	defer close(run.done)
	defer release()
	err := run.service.Run(ctx)
	unexpected := err != nil && ctx.Err() == nil
	run.cancel()
	run.mu.Lock()
	defer run.mu.Unlock()
	run.status.Running, run.status.LoggedIn = false, false
	if unexpected {
		run.status.LastError = run.redact(err.Error())
	}
	run.notify()
}

func (service *service) Stop() {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.stop()
	service.parent = nil
}

func (service *service) stop() {
	if service.run == nil {
		return
	}
	service.run.cancel()
	service.run.service.Close()
	<-service.run.done
	service.last = service.run.snapshot()
	service.run = nil
}

func (service *service) Status() Status {
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.run == nil {
		return service.last
	}
	return service.run.snapshot()
}

func (run *run) snapshot() Status {
	run.mu.RLock()
	defer run.mu.RUnlock()
	return run.status
}

func (relay *ServerRelay) UpdateConfig(settings config.Relay, gatewayPort int) error {
	return relay.update(settings, gatewayPort)
}

func (relay *ClientRelay) UpdateConfig(settings config.Relay, visitorPort int) error {
	return relay.update(settings, visitorPort)
}

func (service *service) update(relay config.Relay, port int) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	next := settings{relay: relay, port: port, visitor: service.settings.visitor}
	if next == service.settings {
		return nil
	}
	if relay.Enabled {
		if _, _, err := buildConfig(service.dataDir, next); err != nil {
			return err
		}
	}
	previous := service.settings
	service.stop()
	service.settings = next
	if service.parent == nil || service.parent.Err() != nil {
		return nil
	}
	if err := service.start(); err != nil {
		service.settings = previous
		return fmt.Errorf("relay: restart: %w (rollback: %v)", err, service.start())
	}
	return nil
}

type connector struct {
	client.Connector
	run *run
	id  uint64
}

func (run *run) connector(ctx context.Context, common *v1.ClientCommonConfig) client.Connector {
	// Relay routing is explicit; do not inherit a process-wide HTTP proxy.
	direct := *common
	direct.Transport.ProxyURL = ""
	run.mu.Lock()
	run.connectorID++
	id := run.connectorID
	run.mu.Unlock()
	return &connector{Connector: client.NewConnector(ctx, &direct), run: run, id: id}
}

func (connector *connector) Close() error {
	connector.run.mu.Lock()
	if connector.id == connector.run.connectorID {
		connector.run.status.LoggedIn, connector.run.status.LoginKnown = false, true
		connector.run.notify()
	}
	connector.run.mu.Unlock()
	return connector.Connector.Close()
}

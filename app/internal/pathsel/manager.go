package pathsel

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"icontext/internal/tunnel"
)

const (
	PathLAN     = "lan"
	PathRelay   = "relay"
	PathOffline = "offline"

	lanBudget          = 500 * time.Millisecond
	discoveryBudget    = 100 * time.Millisecond
	relayBudget        = time.Second
	reevaluateInterval = 30 * time.Second
	drainInterval      = 100 * time.Millisecond
	drainIdle          = 5 * time.Second
)

var ErrOffline = errors.New("pathsel: offline")

// Dialer must verify the gateway and honor context cancellation, as tunnel.Dial does.
type Dialer func(context.Context, string, *tls.Config) (*tunnel.Session, error)

type Options struct {
	TLSConfig          *tls.Config
	ManualLANAddresses []string
	// Discover must honor its context; its 100 ms budget leaves time for TLS.
	Discover       func(context.Context) []netip.AddrPort
	RelayAddress   string
	NetworkChanges <-chan struct{}
	Clock          Clock
	Dial           Dialer
	// OnChange must not call back into the manager.
	OnChange func(Status)
}

type Status struct {
	Path      string        `json:"path"`
	Address   string        `json:"address"`
	RTT       time.Duration `json:"rtt"`
	LastError string        `json:"last_error"`
	ChangedAt time.Time     `json:"changed_at"`
}

type Manager struct {
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	options   Options
	optionsMu sync.RWMutex
	updates   chan struct{}
	clock     Clock
	mu        sync.RWMutex
	current   *tunnel.Session
	status    Status
	workers   sync.WaitGroup
	closeOnce sync.Once
}

var _ tunnel.SessionSource = (*Manager)(nil)

// NewManager starts selection asynchronously. Close waits for all sessions and workers.
func NewManager(ctx context.Context, options Options) (*Manager, error) {
	if options.TLSConfig == nil || options.TLSConfig.RootCAs == nil || options.TLSConfig.InsecureSkipVerify {
		return nil, errors.New("pathsel: verified TLS configuration with explicit CA roots is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	options.TLSConfig = options.TLSConfig.Clone()
	options.ManualLANAddresses = append([]string(nil), options.ManualLANAddresses...)
	if options.RelayAddress == "" {
		options.RelayAddress = "127.0.0.1:27210"
	}
	if options.Clock == nil {
		options.Clock = realClock{}
	}
	if options.Dial == nil {
		options.Dial = tunnel.Dial
	}
	ctx, cancel := context.WithCancel(ctx)
	manager := &Manager{
		ctx: ctx, cancel: cancel, done: make(chan struct{}), options: options, clock: options.Clock,
		updates: make(chan struct{}, 1),
		status:  Status{Path: PathOffline, ChangedAt: options.Clock.Now().UTC()},
	}
	manager.notify()
	go manager.run()
	return manager, nil
}

type Candidates struct {
	ManualLANAddresses []string
	RelayAddress       string
	Discover           func(context.Context) []netip.AddrPort
	Dial               Dialer
}

// UpdateCandidates keeps established sessions and re-evaluates using a coherent
// candidate snapshot. An old in-flight evaluation is discarded by the loop.
func (manager *Manager) UpdateCandidates(next Candidates) {
	manager.optionsMu.Lock()
	manager.options.ManualLANAddresses = append([]string{}, next.ManualLANAddresses...)
	manager.options.RelayAddress = next.RelayAddress
	manager.options.Discover, manager.options.Dial = next.Discover, next.Dial
	manager.optionsMu.Unlock()
	select {
	case manager.updates <- struct{}{}:
	default:
	}
}

func (manager *Manager) candidateOptions() Options {
	manager.optionsMu.RLock()
	defer manager.optionsMu.RUnlock()
	return manager.options
}

func (manager *Manager) Current() (*tunnel.Session, error) {
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	if manager.ctx.Err() != nil {
		return nil, net.ErrClosed
	}
	if !alive(manager.current) {
		return nil, ErrOffline
	}
	return manager.current, nil
}

func (manager *Manager) Status() Status {
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	return manager.status
}

func (manager *Manager) Close() error {
	manager.closeOnce.Do(manager.cancel)
	<-manager.done
	return nil
}

func (manager *Manager) publish(session *tunnel.Session, path, address string, err error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if manager.current != session || manager.status.Path != path || manager.status.Address != address {
		manager.status.ChangedAt = manager.clock.Now().UTC()
		manager.status.RTT = 0
	}
	manager.current = session
	manager.status.Path, manager.status.Address = path, address
	manager.status.LastError = errorText(err)
	manager.notify()
}

func (manager *Manager) setError(err error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	manager.status.LastError = errorText(err)
	manager.notify()
}

func (manager *Manager) notify() {
	if manager.options.OnChange != nil {
		manager.options.OnChange(manager.status)
	}
}

func alive(session *tunnel.Session) bool {
	if session == nil {
		return false
	}
	select {
	case <-session.Done():
		return false
	default:
		return true
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

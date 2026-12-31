package clientapp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pathsel"
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/tunnel"
)

type fakePathManager struct {
	mu      sync.Mutex
	session *tunnel.Session
	err     error
}

func (manager *fakePathManager) Current() (*tunnel.Session, error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if manager.err != nil {
		return nil, manager.err
	}
	if manager.session == nil {
		return nil, pathsel.ErrOffline
	}
	return manager.session, nil
}

func (manager *fakePathManager) set(session *tunnel.Session, err error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	manager.session = session
	manager.err = err
}

func (*fakePathManager) Status() pathsel.Status              { return pathsel.Status{Path: pathsel.PathLAN} }
func (*fakePathManager) UpdateCandidates(pathsel.Candidates) {}
func (*fakePathManager) Close() error                        { return nil }

func newPoolFixture(t *testing.T, promAddress string) (*App, *fakePathManager, func() *tunnel.Session) {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	serverID, err := pki.NewServer(ca)
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := pki.NewClient(ca, "pool-client")
	if err != nil {
		t.Fatal(err)
	}
	caPEM, _, err := ca.PEM()
	if err != nil {
		t.Fatal(err)
	}
	serverCert, serverKey, err := serverID.PEM()
	if err != nil {
		t.Fatal(err)
	}
	clientCert, clientKey, err := clientID.PEM()
	if err != nil {
		t.Fatal(err)
	}
	clients, err := registry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clients.Add("pool-client", pki.Fingerprint(clientID.Certificate)); err != nil {
		t.Fatal(err)
	}
	gateway, err := tunnel.NewGateway(config.Server{
		Targets: map[string]string{"prometheus": promAddress},
		PKI: config.ServerPKI{
			CACertPEM:     string(caPEM),
			ServerCertPEM: string(serverCert),
			ServerKeyPEM:  string(serverKey),
		},
	}, clients)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- gateway.Serve(listener) }()
	t.Cleanup(func() {
		gateway.Close()
		listener.Close()
		<-served
	})

	tlsConfig, err := pki.ClientTLSConfig(caPEM, clientCert, clientKey)
	if err != nil {
		t.Fatal(err)
	}
	dial := func() *tunnel.Session {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		session, err := tunnel.Dial(ctx, listener.Addr().String(), tlsConfig)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		return session
	}
	manager := &fakePathManager{}
	ctx, cancel := context.WithCancel(context.Background())
	run := &runtime{ctx: ctx, cancel: cancel, manager: manager, events: applog.NewRecorder(nil)}
	app := &App{run: run, events: applog.NewRecorder(nil)}
	t.Cleanup(app.Stop)
	return app, manager, dial
}

func TestDashboardOverlappingRangesAndCancellationCleanup(t *testing.T) {
	var queries atomic.Int64
	var gateOnce sync.Once
	blockFirst := make(chan struct{})
	entered := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if queries.Add(1) == 1 {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-blockFirst:
			case <-request.Context().Done():
				return
			}
		}
		writePromResponse(writer, request, "10")
	}))
	defer server.Close()
	defer gateOnce.Do(func() { close(blockFirst) })

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	session := dial()
	manager.set(session, nil)

	errs := make(chan error, 2)
	go func() { _, err := app.Dashboard("1h"); errs <- err }()
	go func() { _, err := app.Dashboard("6h"); errs <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first dashboard request did not reach prometheus")
	}
	gateOnce.Do(func() { close(blockFirst) })
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	waitZeroStreams(t, session)

	// Cancel runtime during a blocked request and confirm prompt error and stream cleanup.
	blockCancel := make(chan struct{})
	var enteredCancel atomic.Bool
	cancelServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		enteredCancel.Store(true)
		select {
		case <-blockCancel:
		case <-request.Context().Done():
		}
	}))
	defer cancelServer.Close()
	defer close(blockCancel)

	cancelApp, cancelManager, cancelDial := newPoolFixture(t, strings.TrimPrefix(cancelServer.URL, "http://"))
	cancelSession := cancelDial()
	cancelManager.set(cancelSession, nil)
	cancelDone := make(chan error, 1)
	go func() { _, err := cancelApp.Dashboard("1h"); cancelDone <- err }()
	deadline := time.Now().Add(2 * time.Second)
	for !enteredCancel.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	started := time.Now()
	cancelApp.Stop()
	select {
	case err := <-cancelDone:
		if err == nil {
			t.Fatal("expected canceled dashboard error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled dashboard hung")
	}
	if time.Since(started) > time.Second {
		t.Fatalf("cancel took too long: %s", time.Since(started))
	}
	waitZeroStreams(t, cancelSession)
}

func TestDashboardSessionUpgradeRetiresOldPoolIndependently(t *testing.T) {
	var queries atomic.Int64
	var releaseOldOnce sync.Once
	oldBlocked := make(chan struct{})
	enteredOld := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries.Add(1)
		if strings.Contains(request.URL.RawQuery, "%5B1h%5D") {
			select {
			case enteredOld <- struct{}{}:
			default:
			}
			select {
			case <-oldBlocked:
			case <-request.Context().Done():
				return
			}
		}
		writePromResponse(writer, request, "42")
	}))
	defer server.Close()
	defer releaseOldOnce.Do(func() { close(oldBlocked) })

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	oldSession := dial()
	newSession := dial()
	manager.set(oldSession, nil)

	oldDone := make(chan error, 1)
	go func() { _, err := app.Dashboard("1h"); oldDone <- err }()
	select {
	case <-enteredOld:
	case <-time.After(2 * time.Second):
		t.Fatal("old session request did not start")
	}

	// Simulate relay-to-LAN upgrade while old session request is in flight.
	manager.set(newSession, nil)
	newResult, err := app.Dashboard("6h")
	if err != nil || newResult.KPI.Chunks != 42 {
		t.Fatalf("new session dashboard failed: %v, %+v", err, newResult.KPI)
	}
	app.dashboardMu.Lock()
	poolAfterUpgrade := app.dashboard
	app.dashboardMu.Unlock()
	if poolAfterUpgrade == nil || poolAfterUpgrade.session != newSession {
		t.Fatal("upgrade did not install replacement pool")
	}

	// Unblock old session request; releasing it must not touch newSession's pool or cache.
	releaseOldOnce.Do(func() { close(oldBlocked) })
	if err := <-oldDone; err != nil {
		t.Fatalf("in-flight old session request failed during upgrade: %v", err)
	}
	waitZeroStreams(t, oldSession)
	waitZeroStreams(t, newSession)
	queriesAfterBoth := queries.Load()
	if queriesAfterBoth != 44 {
		t.Fatalf("expected 44 total queries across old and new sessions, got %d", queriesAfterBoth)
	}

	cachedNew, err := app.Dashboard("6h")
	if err != nil || !cachedNew.UpdatedAt.Equal(newResult.UpdatedAt) || queries.Load() != queriesAfterBoth {
		t.Fatalf("old pool release disturbed replacement pool cache: err=%v queries=%d want=%d", err, queries.Load(), queriesAfterBoth)
	}
}

func TestDashboardIdleRotationTriggersFreshBatch(t *testing.T) {
	var queries atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries.Add(1)
		writePromResponse(writer, request, strconv.Itoa(7))
	}))
	defer server.Close()

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	first := dial()
	second := dial()
	manager.set(first, nil)
	if _, err := app.Dashboard("1h"); err != nil {
		t.Fatal(err)
	}
	if queries.Load() != 22 {
		t.Fatalf("first batch queries = %d; want 22", queries.Load())
	}
	manager.set(second, nil)
	if _, err := app.Dashboard("1h"); err != nil {
		t.Fatal(err)
	}
	if queries.Load() != 44 {
		t.Fatalf("rotated session reused cached batch: queries = %d; want 44", queries.Load())
	}
	waitZeroStreams(t, first)
	waitZeroStreams(t, second)
}

func writePromResponse(writer http.ResponseWriter, request *http.Request, scalar string) {
	if request.URL.Path == "/api/v1/query_range" {
		_, _ = io.WriteString(writer, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1796644770,"1"],[1796644800,"2"]]}]}}`)
		return
	}
	_, _ = io.WriteString(writer, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1796644800,"`+scalar+`"]}]}}`)
}

func waitZeroStreams(t *testing.T, session *tunnel.Session) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for session.Streams() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := session.Streams(); got != 0 {
		t.Fatalf("session retained %d streams after dashboard batch", got)
	}
}

func TestStaleRuntimeAcquireDoesNotDetachNewRuntimePool(t *testing.T) {
	var queries atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries.Add(1)
		writePromResponse(writer, request, "7")
	}))
	defer server.Close()

	app, oldManager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	oldRun := app.run
	oldSession := dial()
	oldManager.set(oldSession, nil)

	newManager := &fakePathManager{}
	newCtx, newCancel := context.WithCancel(context.Background())
	newRun := &runtime{ctx: newCtx, cancel: newCancel, manager: newManager, events: applog.NewRecorder(nil)}
	newSession := dial()
	newManager.set(newSession, nil)

	var newPool *dashboardPool
	var rotatedErr error
	_, _, err := app.acquireDashboardPoolWithHook(func() {
		oldRun.Close()
		app.mu.Lock()
		app.run = newRun
		app.mu.Unlock()
		if _, rotatedErr = app.Dashboard("1h"); rotatedErr == nil {
			app.dashboardMu.Lock()
			newPool = app.dashboard
			app.dashboardMu.Unlock()
		}
	})
	if rotatedErr != nil || newPool == nil || newPool.run != newRun {
		t.Fatalf("new runtime dashboard failed: err=%v pool=%v", rotatedErr, newPool)
	}
	if err == nil {
		t.Fatal("stale runtime acquire unexpectedly succeeded")
	}
	app.dashboardMu.Lock()
	currentPool := app.dashboard
	app.dashboardMu.Unlock()
	if currentPool != newPool {
		t.Fatal("stale runtime acquire detached the new runtime's pool")
	}
	beforeQueries := queries.Load()
	if _, err := app.Dashboard("1h"); err != nil {
		t.Fatalf("subsequent dashboard failed: %v", err)
	}
	if queries.Load() != beforeQueries {
		t.Fatalf("new runtime cache was lost: queries before=%d after=%d", beforeQueries, queries.Load())
	}
	waitZeroStreams(t, oldSession)
	waitZeroStreams(t, newSession)
}

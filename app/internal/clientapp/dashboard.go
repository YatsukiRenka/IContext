package clientapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"icontext/internal/metrics"
	"icontext/internal/pathsel"
	"icontext/internal/tunnel"
)

const dashboardIdleTimeout = 2 * time.Second

var ErrPrometheusTarget = errors.New("clientapp: server is too old or the prometheus target is missing")

type dashboardPool struct {
	run       *runtime
	session   *tunnel.Session
	client    *metrics.Client
	active    int
	inventory inventoryCache
}

func (app *App) Dashboard(value string) (metrics.Dashboard, error) {
	pool, ctx, err := app.acquireDashboardPool()
	if err != nil {
		return metrics.Dashboard{}, err
	}
	defer app.releaseDashboardPool(pool)
	return pool.client.Dashboard(ctx, value)
}

func (app *App) acquireDashboardPool() (*dashboardPool, context.Context, error) {
	return app.acquireDashboardPoolWithHook(nil)
}

func (app *App) acquireDashboardPoolWithHook(beforeLock func()) (*dashboardPool, context.Context, error) {
	app.mu.Lock()
	run := app.run
	if run == nil || run.ctx.Err() != nil || run.manager == nil {
		app.mu.Unlock()
		app.retireDashboardPoolFor(run)
		return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
	}
	runCtx, manager := run.ctx, run.manager
	app.mu.Unlock()

	if beforeLock != nil {
		beforeLock()
	}

	app.dashboardMu.Lock()
	if runCtx.Err() != nil {
		retired := app.detachDashboardPoolForLocked(run)
		app.dashboardMu.Unlock()
		closeDashboardPool(retired)
		return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
	}
	session, err := manager.Current()
	if err != nil || runCtx.Err() != nil {
		retired := app.detachDashboardPoolForLocked(run)
		app.dashboardMu.Unlock()
		closeDashboardPool(retired)
		if err != nil {
			return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
		}
		return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
	}
	if app.dashboard != nil && app.dashboard.run == run && app.dashboard.session == session {
		pool := app.dashboard
		pool.active++
		app.dashboardMu.Unlock()
		return pool, runCtx, nil
	}
	client, err := metrics.NewClient("http://prometheus", dashboardHTTPClient(session))
	if err != nil {
		app.dashboardMu.Unlock()
		return nil, nil, err
	}
	retired := app.dashboard
	pool := &dashboardPool{run: run, session: session, client: client, active: 1}
	app.dashboard = pool
	app.dashboardMu.Unlock()
	closeDashboardPool(retired)
	return pool, runCtx, nil
}

func (app *App) releaseDashboardPool(pool *dashboardPool) {
	app.dashboardMu.Lock()
	pool.active--
	shouldClose := pool.active == 0
	app.dashboardMu.Unlock()
	if shouldClose {
		pool.client.CloseIdleConnections()
	}
}

func (app *App) retireDashboardPool() {
	app.dashboardMu.Lock()
	retired := app.detachDashboardPoolLocked()
	app.dashboardMu.Unlock()
	closeDashboardPool(retired)
}

func (app *App) retireDashboardPoolFor(expected *runtime) {
	app.dashboardMu.Lock()
	retired := app.detachDashboardPoolForLocked(expected)
	app.dashboardMu.Unlock()
	closeDashboardPool(retired)
}

func (app *App) detachDashboardPoolForLocked(expected *runtime) *dashboardPool {
	if app.dashboard == nil {
		return nil
	}
	if expected == nil {
		if app.dashboard.run != nil && app.dashboard.run.ctx.Err() == nil {
			return nil
		}
		return app.detachDashboardPoolLocked()
	}
	if app.dashboard.run != expected {
		return nil
	}
	return app.detachDashboardPoolLocked()
}

func (app *App) detachDashboardPoolLocked() *dashboardPool {
	retired := app.dashboard
	app.dashboard = nil
	return retired
}

func closeDashboardPool(pool *dashboardPool) {
	if pool != nil {
		pool.client.CloseIdleConnections()
	}
}

func dashboardHTTPClient(session *tunnel.Session) *http.Client {
	transport := metrics.NewTransport()
	transport.IdleConnTimeout = dashboardIdleTimeout
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		stream, err := session.OpenContext(ctx, "prometheus")
		var openError *tunnel.OpenError
		if errors.As(err, &openError) && openError.Status == tunnel.StatusUnknownTarget {
			return nil, ErrPrometheusTarget
		}
		return stream, err
	}
	return &http.Client{Transport: transport, Timeout: metrics.RequestTimeout}
}

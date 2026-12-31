package clientapp

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"icontext/internal/metrics"
	"icontext/internal/pathsel"
)

const codebaseInventoryTTL = 5 * time.Second

type inventoryCall struct {
	done     chan struct{}
	serverID string
	rows     []metrics.Codebase
	err      error
	waiters  int
	cancel   context.CancelFunc
}

type inventoryCache struct {
	mu        sync.Mutex
	serverID  string
	rows      []metrics.Codebase
	valid     bool
	expiresAt time.Time
	pending   *inventoryCall
}

type inventoryTestHooks struct {
	afterCacheHit func()
	beforePublish func()
	afterPublish  func()
}

func (app *App) CodebaseInventory(ctx context.Context) ([]metrics.Codebase, error) {
	return app.codebaseInventoryWithHooks(ctx, time.Now, inventoryTestHooks{})
}

func (app *App) codebaseInventory(ctx context.Context, now func() time.Time) ([]metrics.Codebase, error) {
	return app.codebaseInventoryWithHooks(ctx, now, inventoryTestHooks{})
}

func (app *App) codebaseInventoryWithHooks(ctx context.Context, now func() time.Time, hooks inventoryTestHooks) ([]metrics.Codebase, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pool, runCtx, err := app.acquireDashboardPool()
	if err != nil {
		return nil, err
	}
	defer app.releaseDashboardPool(pool)

	serverID, run, ok := app.inventoryIdentity(pool)
	if !ok {
		return nil, inventoryOfflineErr()
	}
	reqCtx, cancelReq := context.WithCancel(ctx)
	stopRun := context.AfterFunc(runCtx, cancelReq)
	defer func() {
		stopRun()
		cancelReq()
	}()

	cached, call, queryCtx, queryCancel := app.lookupOrStartInventory(pool, runCtx, serverID, now)
	if cached != nil {
		if hooks.afterCacheHit != nil {
			hooks.afterCacheHit()
		}
		if err := reqCtx.Err(); err != nil {
			return nil, err
		}
		if !app.isInventoryValid(pool, run, serverID) {
			return nil, inventoryOfflineErr()
		}
		return cached, nil
	}
	if queryCtx != nil {
		app.retainDashboardPool(pool)
		go app.fetchInventory(pool, run, serverID, call, queryCtx, queryCancel, now, hooks)
	}
	return app.waitInventory(reqCtx, pool, run, serverID, call)
}

func (app *App) lookupOrStartInventory(pool *dashboardPool, runCtx context.Context, serverID string, now func() time.Time) ([]metrics.Codebase, *inventoryCall, context.Context, context.CancelFunc) {
	cache := &pool.inventory
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.valid && cache.serverID == serverID && now().Before(cache.expiresAt) {
		return cloneCodebases(cache.rows), nil, nil, nil
	}
	if cache.pending != nil && cache.pending.serverID == serverID {
		cache.pending.waiters++
		return nil, cache.pending, nil, nil
	}
	queryCtx, queryCancel := context.WithTimeout(runCtx, metrics.RequestTimeout)
	call := &inventoryCall{
		done:     make(chan struct{}),
		serverID: serverID,
		waiters:  1,
		cancel:   queryCancel,
	}
	cache.pending = call
	return nil, call, queryCtx, queryCancel
}

func (app *App) fetchInventory(pool *dashboardPool, run *runtime, serverID string, call *inventoryCall, queryCtx context.Context, queryCancel context.CancelFunc, now func() time.Time, hooks inventoryTestHooks) {
	defer app.releaseDashboardPool(pool)
	defer queryCancel()

	rows, err := pool.client.CodebaseInventory(queryCtx)
	if hooks.beforePublish != nil {
		hooks.beforePublish()
	}
	stillValid := app.isInventoryValid(pool, run, serverID)

	cache := &pool.inventory
	cache.mu.Lock()
	isCurrentCall := cache.pending == call
	switch {
	case isCurrentCall && stillValid && err == nil && queryCtx.Err() == nil:
		cache.serverID = serverID
		cache.rows = cloneCodebases(rows)
		cache.valid = true
		cache.expiresAt = now().Add(codebaseInventoryTTL)
		call.rows = cloneCodebases(rows)
	case !stillValid:
		if isCurrentCall {
			cache.valid = false
			cache.rows = nil
		}
		call.err = inventoryOfflineErr()
	case err != nil:
		call.err = err
	case queryCtx.Err() != nil:
		call.err = queryCtx.Err()
	default:
		call.err = context.Canceled
	}
	if isCurrentCall {
		cache.pending = nil
	}
	close(call.done)
	cache.mu.Unlock()
	if hooks.afterPublish != nil {
		hooks.afterPublish()
	}
}

func (app *App) waitInventory(reqCtx context.Context, pool *dashboardPool, run *runtime, serverID string, call *inventoryCall) ([]metrics.Codebase, error) {
	select {
	case <-call.done:
		if err := reqCtx.Err(); err != nil {
			return nil, err
		}
		if call.err != nil {
			return nil, call.err
		}
		if !app.isInventoryValid(pool, run, serverID) {
			return nil, inventoryOfflineErr()
		}
		return cloneCodebases(call.rows), nil
	case <-reqCtx.Done():
		var cancel context.CancelFunc
		cache := &pool.inventory
		cache.mu.Lock()
		call.waiters--
		if call.waiters == 0 {
			if cache.pending == call {
				cache.pending = nil
			}
			cancel = call.cancel
		}
		cache.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return nil, reqCtx.Err()
	}
}

func (app *App) retainDashboardPool(pool *dashboardPool) {
	app.dashboardMu.Lock()
	pool.active++
	app.dashboardMu.Unlock()
}

func (app *App) inventoryIdentity(pool *dashboardPool) (string, *runtime, bool) {
	app.mu.Lock()
	run := app.run
	serverID := app.settings.ServerID
	app.mu.Unlock()
	if run == nil || run.ctx.Err() != nil || run.manager == nil {
		return "", nil, false
	}
	session, err := run.manager.Current()
	if err != nil || session != pool.session {
		return "", nil, false
	}
	app.dashboardMu.Lock()
	current := app.dashboard == pool
	app.dashboardMu.Unlock()
	return serverID, run, current
}

func (app *App) isInventoryValid(pool *dashboardPool, run *runtime, serverID string) bool {
	app.mu.Lock()
	same := app.run == run && app.settings.ServerID == serverID
	app.mu.Unlock()
	if !same || run == nil || run.ctx.Err() != nil || run.manager == nil {
		return false
	}
	session, err := run.manager.Current()
	if err != nil || session != pool.session {
		return false
	}
	app.dashboardMu.Lock()
	current := app.dashboard == pool
	app.dashboardMu.Unlock()
	return current
}

func cloneCodebases(rows []metrics.Codebase) []metrics.Codebase {
	if len(rows) == 0 {
		return []metrics.Codebase{}
	}
	return slices.Clone(rows)
}

func inventoryOfflineErr() error {
	return fmt.Errorf("clientapp: codebase inventory: %w", pathsel.ErrOffline)
}

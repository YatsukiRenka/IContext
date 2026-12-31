package clientapp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/pathsel"
)

func TestCodebaseInventoryCacheCoalesceExpiryAndIsolation(t *testing.T) {
	const expr = "max by (codebase_path, collection_name) (icontext_collection_rows)"
	var queries atomic.Int64
	var releaseOnce sync.Once
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var empty atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || r.URL.Query().Get("query") != expr {
			t.Errorf("unexpected query: %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if queries.Add(1) == 1 {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		if empty.Load() {
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\A","collection_name":"col_a"},"value":[1796644800,"12"]}]}}`)
	}))
	defer server.Close()
	defer releaseOnce.Do(func() { close(release) })

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	session := dial()
	manager.set(session, nil)

	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC).UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()) }

	var wg sync.WaitGroup
	wg.Add(2)
	results := make([][]string, 2)
	errs := make([]error, 2)
	for i := range 2 {
		go func(idx int) {
			defer wg.Done()
			rows, err := app.codebaseInventory(context.Background(), now)
			errs[idx] = err
			if len(rows) > 0 {
				results[idx] = []string{rows[0].Path}
				rows[0].Path = "mutated"
			}
		}(i)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("inventory query did not start")
	}
	releaseOnce.Do(func() { close(release) })
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || queries.Load() != 1 {
		t.Fatalf("coalesce failed: errs=%v queries=%d", errs, queries.Load())
	}
	if len(results[0]) != 1 || results[0][0] != `D:\Work\A` || len(results[1]) != 1 || results[1][0] != `D:\Work\A` {
		t.Fatalf("unexpected rows: %v", results)
	}
	// Cached hit within 5s must not re-query or expose caller mutation.
	clock.Add(int64(5*time.Second - time.Nanosecond))
	cached, err := app.codebaseInventory(context.Background(), now)
	if err != nil || queries.Load() != 1 || cached[0].Path != `D:\Work\A` {
		t.Fatalf("cache hit wrong: rows=%+v err=%v queries=%d", cached, err, queries.Load())
	}
	// Expiry fetches empty result and caches empty result for 5s.
	empty.Store(true)
	clock.Add(1)
	emptyRows, err := app.codebaseInventory(context.Background(), now)
	if err != nil || emptyRows == nil || len(emptyRows) != 0 || queries.Load() != 2 {
		t.Fatalf("expiry empty wrong: rows=%#v err=%v queries=%d", emptyRows, err, queries.Load())
	}
	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 2 {
		t.Fatalf("empty inventory was not cached: err=%v queries=%d", err, queries.Load())
	}
	waitZeroStreams(t, session)
}

func TestCodebaseInventoryInvalidationAndErrors(t *testing.T) {
	var queries atomic.Int64
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\A","collection_name":"col_a"},"value":[1796644800,"5"]}]}}`)
	}))
	defer server.Close()

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	first := dial()
	manager.set(first, nil)

	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC).UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()) }

	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 1 {
		t.Fatalf("initial fetch: err=%v queries=%d", err, queries.Load())
	}
	// ServerID change invalidates cache immediately within TTL.
	app.mu.Lock()
	app.settings.ServerID = "srv-2"
	app.mu.Unlock()
	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 2 {
		t.Fatalf("server ID change reused cache: err=%v queries=%d", err, queries.Load())
	}
	// Session upgrade within TTL creates new pool and fetches fresh inventory.
	second := dial()
	manager.set(second, nil)
	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 3 {
		t.Fatalf("session upgrade reused cache: err=%v queries=%d", err, queries.Load())
	}
	// Failure after expiry must not return stale data or cache empty success.
	fail.Store(true)
	clock.Add(int64(5 * time.Second))
	if _, err := app.codebaseInventory(context.Background(), now); err == nil {
		t.Fatal("failed refresh returned stale cached rows")
	}
	if _, err := app.codebaseInventory(context.Background(), now); err == nil || queries.Load() != 5 {
		t.Fatalf("failure was cached: err=%v queries=%d", err, queries.Load())
	}
	// Offline returns ErrOffline promptly.
	manager.set(nil, pathsel.ErrOffline)
	if _, err := app.codebaseInventory(context.Background(), now); !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("offline error = %v", err)
	}
	waitZeroStreams(t, first)
	waitZeroStreams(t, second)
}

func TestCodebaseInventoryStopAndReconnectWithinTTL(t *testing.T) {
	var queries atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\A","collection_name":"col_a"},"value":[1796644800,"9"]}]}}`)
	}))
	defer server.Close()

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	first := dial()
	manager.set(first, nil)

	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC).UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()) }

	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 1 {
		t.Fatalf("initial fetch: err=%v queries=%d", err, queries.Load())
	}
	app.Stop()
	if _, err := app.codebaseInventory(context.Background(), now); !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("stopped inventory error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	reconnected := dial()
	manager.set(reconnected, nil)
	app.mu.Lock()
	app.run = &runtime{ctx: ctx, cancel: cancel, manager: manager, events: app.events}
	app.mu.Unlock()
	if _, err := app.codebaseInventory(context.Background(), now); err != nil || queries.Load() != 2 {
		t.Fatalf("reconnect within TTL reused stale pool: err=%v queries=%d", err, queries.Load())
	}
	waitZeroStreams(t, first)
	waitZeroStreams(t, reconnected)
}

func TestCodebaseInventoryCancelSoleWaiterAndConcurrentDashboard(t *testing.T) {
	var entered atomic.Bool
	block := make(chan struct{})
	var closeOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Store(true)
		select {
		case <-block:
		case <-r.Context().Done():
			return
		}
		if r.URL.Path == "/api/v1/query_range" {
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer server.Close()
	defer closeOnce.Do(func() { close(block) })

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	session := dial()
	manager.set(session, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := app.CodebaseInventory(ctx); done <- err }()
	deadline := time.Now().Add(2 * time.Second)
	for !entered.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled inventory lookup hung")
	}
	waitZeroStreams(t, session)

	closeOnce.Do(func() { close(block) })
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := app.Dashboard("1h"); err != nil {
			t.Errorf("dashboard: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := app.CodebaseInventory(context.Background()); err != nil {
			t.Errorf("inventory: %v", err)
		}
	}()
	wg.Wait()
	waitZeroStreams(t, session)
}

func TestCodebaseInventoryCacheHitRevalidatesIdentityAndCallerContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\A","collection_name":"col_a"},"value":[1796644800,"5"]}]}}`)
	}))
	defer server.Close()

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	session := dial()
	manager.set(session, nil)
	now := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }

	if _, err := app.codebaseInventory(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err := app.codebaseInventoryWithHooks(ctx, now, inventoryTestHooks{
		afterCacheHit: cancel,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cache hit after caller cancel = %v, want context.Canceled", err)
	}

	_, err = app.codebaseInventoryWithHooks(context.Background(), now, inventoryTestHooks{
		afterCacheHit: func() {
			app.mu.Lock()
			app.settings.ServerID = "srv-2"
			app.mu.Unlock()
		},
	})
	if !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("cache hit after serverID change = %v, want ErrOffline", err)
	}
	waitZeroStreams(t, session)
}

func TestCancelledInventoryFetchDoesNotOverwriteNewerCache(t *testing.T) {
	var queries atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if queries.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\Stale","collection_name":"col_old"},"value":[1796644800,"1"]}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"codebase_path":"D:\\Work\\Fresh","collection_name":"col_new"},"value":[1796644800,"2"]}]}}`)
	}))
	defer server.Close()

	app, manager, dial := newPoolFixture(t, strings.TrimPrefix(server.URL, "http://"))
	app.settings.ServerID = "srv-1"
	session := dial()
	manager.set(session, nil)
	now := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }

	paused1 := make(chan struct{})
	resume1 := make(chan struct{})
	finished1 := make(chan struct{})
	var resumeOnce sync.Once
	defer resumeOnce.Do(func() { close(resume1) })

	ctx1, cancel1 := context.WithCancel(context.Background())
	err1 := make(chan error, 1)
	go func() {
		_, err := app.codebaseInventoryWithHooks(ctx1, now, inventoryTestHooks{
			beforePublish: func() {
				close(paused1)
				<-resume1
			},
			afterPublish: func() {
				close(finished1)
			},
		})
		err1 <- err
	}()
	select {
	case <-paused1:
	case <-time.After(2 * time.Second):
		t.Fatal("first inventory fetch did not pause before publish")
	}
	// Cancel sole waiter so pending is cleared and a second query caches fresh data.
	cancel1()
	select {
	case err := <-err1:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled call error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled waiter did not return")
	}

	fresh, err := app.codebaseInventory(context.Background(), now)
	if err != nil || len(fresh) != 1 || fresh[0].Path != `D:\Work\Fresh` {
		t.Fatalf("second fetch = %+v, %v", fresh, err)
	}
	// Let the obsolete first fetch resume and finish exiting cache.mu before checking.
	resumeOnce.Do(func() { close(resume1) })
	select {
	case <-finished1:
	case <-time.After(2 * time.Second):
		t.Fatal("first fetch did not finish")
	}
	cached, err := app.codebaseInventory(context.Background(), now)
	if err != nil || queries.Load() != 2 || len(cached) != 1 || cached[0].Path != `D:\Work\Fresh` {
		t.Fatalf("stale canceled fetch overwrote newer cache: rows=%+v queries=%d err=%v", cached, queries.Load(), err)
	}
	waitZeroStreams(t, session)
}

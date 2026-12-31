package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCodebaseInventoryUsesSingleInstantQueryAndSorts(t *testing.T) {
	client, count := newFixture(t, "")
	rows, err := client.CodebaseInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count.Load() != 1 {
		t.Fatalf("inventory queries = %d, want 1", count.Load())
	}
	if len(rows) != 2 || rows[0].Path != `D:\Work\A` || rows[1].Path != `D:\Work\Z` {
		t.Fatalf("unexpected inventory rows: %+v", rows)
	}
}

func TestCodebaseInventoryHandlesEmptyAndErrors(t *testing.T) {
	emptyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || r.URL.Query().Get("query") != codebaseInventoryExpr {
			t.Errorf("unexpected request: %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer emptyServer.Close()
	client, err := NewClient(emptyServer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := client.CodebaseInventory(context.Background())
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty inventory = %#v, %v", rows, err)
	}

	failClient, _ := newFixture(t, codebaseInventoryExpr)
	if _, err := failClient.CodebaseInventory(context.Background()); err == nil {
		t.Fatal("failed query returned nil error")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.CodebaseInventory(canceled); err == nil {
		t.Fatal("canceled context succeeded")
	}
}

func TestCodebaseInventorySharesConcurrencyCapWithDashboard(t *testing.T) {
	var current, peak atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := current.Add(1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}
		defer current.Add(-1)
		if r.URL.Path == "/api/v1/query_range" {
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := client.Dashboard(context.Background(), "1h"); err != nil {
			t.Errorf("dashboard: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := client.CodebaseInventory(context.Background()); err != nil {
			t.Errorf("inventory: %v", err)
		}
	}()
	wg.Wait()
	if peak.Load() > maxConcurrent {
		t.Fatalf("peak concurrency = %d, want <= %d", peak.Load(), maxConcurrent)
	}
}

package metrics

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDashboardCoalescesAndBoundsConcurrentQueries(t *testing.T) {
	var active, count, peak atomic.Int64
	var saturatedOnce, releaseOnce sync.Once
	saturated, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		count.Add(1)
		current := active.Add(1)
		defer active.Add(-1)
		for previous := peak.Load(); current > previous && !peak.CompareAndSwap(previous, current); previous = peak.Load() {
		}
		if current == 6 {
			saturatedOnce.Do(func() { close(saturated) })
		}
		select {
		case <-release:
		case <-request.Context().Done():
			return
		}
		body, _ := cannedResponse(request)
		io.WriteString(writer, body)
	}))
	defer server.Close()
	defer releaseOnce.Do(func() { close(release) })
	client, err := NewClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 8)
	for range 8 {
		go func() {
			value, err := client.Dashboard(ctx, "1h")
			if err == nil && value.KPI.Chunks != 31 {
				err = errors.New("dashboard lost successful data")
			}
			results <- err
		}()
	}
	select {
	case <-saturated:
	case <-ctx.Done():
		t.Fatal("independent queries did not run concurrently")
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer waitCancel()
	if _, err := client.Dashboard(waitCtx, "1h"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cache waiter cancellation = %v", err)
	}
	releaseOnce.Do(func() { close(release) })
	for range 8 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if peak.Load() != 6 || count.Load() != 22 {
		t.Fatalf("peak concurrency = %d, query count = %d; want 6 and 22", peak.Load(), count.Load())
	}
}

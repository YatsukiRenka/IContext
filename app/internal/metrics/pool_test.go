package metrics

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDashboardReusesHTTPConnectionsWithinLimit(t *testing.T) {
	var accepted, closed, queries atomic.Int64
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries.Add(1)
		body, ok := cannedResponse(request)
		if !ok {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(writer, body)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			accepted.Add(1)
		case http.StateClosed:
			closed.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	client, err := NewClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Dashboard(context.Background(), "1h"); err != nil {
		t.Fatal(err)
	}
	firstConns := accepted.Load()
	if queries.Load() != 22 || firstConns == 0 || firstConns > maxConcurrent {
		t.Fatalf("first dashboard queries=%d conns=%d; want 22 queries and <=%d conns", queries.Load(), firstConns, maxConcurrent)
	}
	if _, err := client.Dashboard(context.Background(), "6h"); err != nil {
		t.Fatal(err)
	}
	if queries.Load() != 44 || accepted.Load() > maxConcurrent {
		t.Fatalf("second dashboard queries=%d conns=%d; want 44 queries and <=%d conns", queries.Load(), accepted.Load(), maxConcurrent)
	}
	client.CloseIdleConnections()
	deadline := time.Now().Add(time.Second)
	for closed.Load() < accepted.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closed.Load() < accepted.Load() {
		t.Fatalf("idle connections not closed: closed=%d accepted=%d", closed.Load(), accepted.Load())
	}
}

func TestCloseIdleConnectionsOperatesOnClonedTransport(t *testing.T) {
	var accepted, closed atomic.Int64
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, vectorResponse("1"))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			accepted.Add(1)
		}
		if state == http.StateClosed {
			closed.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	callerTransport := NewTransport()
	client, err := NewClient(server.URL, &http.Client{Transport: callerTransport})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Query(context.Background(), "fake", fixtureTime); err != nil {
		t.Fatal(err)
	}
	client.CloseIdleConnections()
	deadline := time.Now().Add(time.Second)
	for closed.Load() < accepted.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closed.Load() != accepted.Load() || accepted.Load() != 1 {
		t.Fatalf("cloned transport did not close idle conn: accepted=%d closed=%d", accepted.Load(), closed.Load())
	}
}

type staticRoundTripper struct {
	calls atomic.Int32
}

func (rt *staticRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	rt.calls.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(http.NoBody),
		Header:     make(http.Header),
	}, nil
}

func TestNewTransportDefaultsAndCustomRoundTripperPreserved(t *testing.T) {
	transport := NewTransport()
	if transport.Proxy != nil || transport.DisableKeepAlives {
		t.Fatal("default transport must bypass proxy and enable keep-alive")
	}
	if transport.MaxIdleConns != maxConcurrent || transport.MaxIdleConnsPerHost != maxConcurrent || transport.MaxConnsPerHost != maxConcurrent {
		t.Fatalf("unexpected pool bounds: %+v", transport)
	}
	if transport.IdleConnTimeout != 30*time.Second {
		t.Fatalf("idle timeout = %v; want 30s", transport.IdleConnTimeout)
	}

	custom := &staticRoundTripper{}
	client, err := NewClient("http://127.0.0.1:9090", &http.Client{Transport: custom})
	if err != nil {
		t.Fatal(err)
	}
	if client.http.Transport != custom {
		t.Fatal("custom RoundTripper was replaced")
	}
	_, _ = client.Query(context.Background(), "fake", fixtureTime)
	if custom.calls.Load() != 1 {
		t.Fatalf("custom RoundTripper calls = %d; want 1", custom.calls.Load())
	}
}

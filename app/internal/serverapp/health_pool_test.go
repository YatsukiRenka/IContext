package serverapp_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/serverapp"
)

func TestHealthReusesHTTPConnectionsAndKeepsTCPProbe(t *testing.T) {
	var milvusConns, milvusClosed, teiConns, teiClosed atomic.Int64
	milvus := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)
		_, _ = io.WriteString(writer, `{"code":0,"data":[]}`)
	}))
	milvus.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			milvusConns.Add(1)
		}
		if state == http.StateClosed {
			milvusClosed.Add(1)
		}
	}
	milvus.Start()
	defer milvus.Close()

	tei := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, "ok")
	}))
	tei.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			teiConns.Add(1)
		}
		if state == http.StateClosed {
			teiClosed.Add(1)
		}
	}
	tei.Start()
	defer tei.Close()

	app := healthApp(t, milvus.URL, tei.URL)
	settings := app.Settings()
	settings.GatewayPort = freePort(t)
	settings.LANEnabled = false
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !app.Status().Health.TEI.Healthy && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !app.Status().Health.TEI.Healthy {
		t.Fatal("startup health check did not complete")
	}
	const checks = 5
	for range checks {
		health := app.CheckHealth(context.Background())
		if !health.Milvus.Healthy || !health.Milvus.TCP || !health.TEI.Healthy || !health.TEI.TCP {
			t.Fatalf("unexpected health: %+v", health)
		}
	}
	// Startup runs one immediate check plus the explicit checks above.
	if teiConns.Load() != 1 {
		t.Fatalf("TEI accepted %d connections; want 1 reused HTTP connection", teiConns.Load())
	}
	if got := milvusConns.Load(); got < checks+1 {
		t.Fatalf("Milvus accepted %d connections; want at least %d", got, checks+1)
	}
	beforeStop := milvusConns.Load()
	app.Stop()
	deadline = time.Now().Add(time.Second)
	for (teiClosed.Load() < 1 || milvusClosed.Load() < beforeStop) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if teiClosed.Load() < 1 || milvusClosed.Load() < beforeStop {
		t.Fatalf("Stop did not close idle health conns: milvus=%d/%d tei=%d/1", milvusClosed.Load(), beforeStop, teiClosed.Load())
	}
	if health := app.CheckHealth(context.Background()); !health.Milvus.Healthy || !health.TEI.Healthy {
		t.Fatalf("health client unusable after Stop: %+v", health)
	}
}

func TestHealthMatrixMissingCredentialsRefusedAndNon200(t *testing.T) {
	var milvusPosts atomic.Int32
	milvus := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		milvusPosts.Add(1)
		_, _ = io.Copy(io.Discard, request.Body)
		writer.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer milvus.Close()
	tei := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadGateway)
	}))
	defer tei.Close()

	app, err := serverapp.Open(t.TempDir(), serverapp.Options{Protector: &protector{}})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Targets = map[string]string{
		"milvus": strings.TrimPrefix(milvus.URL, "http://"),
		"embed":  strings.TrimPrefix(tei.URL, "http://"),
	}
	settings.Milvus = config.MilvusCredentials{}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	health := app.CheckHealth(context.Background())
	if !health.Milvus.TCP || health.Milvus.Healthy || milvusPosts.Load() != 0 {
		t.Fatalf("missing credentials = %+v posts=%d", health.Milvus, milvusPosts.Load())
	}
	if !health.TEI.TCP || health.TEI.Healthy {
		t.Fatalf("TEI non-200 = %+v", health.TEI)
	}

	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	health = app.CheckHealth(context.Background())
	if !health.Milvus.TCP || health.Milvus.Healthy || milvusPosts.Load() != 1 {
		t.Fatalf("Milvus non-200 = %+v posts=%d", health.Milvus, milvusPosts.Load())
	}

	closed := freePort(t)
	closedAddr := "127.0.0.1:" + itoa(closed)
	settings.Targets = map[string]string{"milvus": closedAddr, "embed": closedAddr}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	health = app.CheckHealth(context.Background())
	if health.Milvus.TCP || health.Milvus.Healthy || health.TEI.TCP || health.TEI.Healthy {
		t.Fatalf("refused target = %+v", health)
	}
}

func TestServerDashboardRetiresIdleMetricsPoolOnTargetChangeAndStop(t *testing.T) {
	first, firstClosed := newCountingPrometheus(t)
	second, secondClosed := newCountingPrometheus(t)
	app, err := serverapp.Open(t.TempDir(), serverapp.Options{Protector: &protector{}})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Targets = map[string]string{"prometheus": strings.TrimPrefix(first.URL, "http://")}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Dashboard("1h"); err != nil {
		t.Fatal(err)
	}
	settings.Targets["prometheus"] = strings.TrimPrefix(second.URL, "http://")
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Dashboard("1h"); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, firstClosed, 1, "first prometheus pool not closed after target change")
	app.Stop()
	waitClosed(t, secondClosed, 1, "second prometheus pool not closed after Stop")
}

func newCountingPrometheus(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	closed := &atomic.Int64{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v1/query_range" {
			_, _ = io.WriteString(writer, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
			return
		}
		_, _ = io.WriteString(writer, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server, closed
}

func waitClosed(t *testing.T, closed *atomic.Int64, want int64, message string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for closed.Load() < want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closed.Load() < want {
		t.Fatalf("%s: closed=%d want>=%d", message, closed.Load(), want)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [12]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[index:])
}

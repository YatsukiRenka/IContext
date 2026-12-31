package clientapp_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/pathsel"
	"icontext/internal/serverapp"
)

func TestDashboardThroughRealGateway(t *testing.T) {
	prometheus, queries, conns := dashboardPrometheusWithConns(t)
	server, client := dashboardCores(t, strings.TrimPrefix(prometheus.URL, "http://"))
	value, err := client.Dashboard("1h")
	if err != nil || len(value.Errors) != 0 {
		t.Fatalf("tunneled dashboard failed: %v, errors=%v", err, value.Errors)
	}
	if value.KPI.Chunks != 42 || value.KPI.TokensTotal != 42 || value.KPI.ClientsOnline != -1 || !value.Sources.Prometheus {
		t.Fatalf("incorrect tunneled KPI: %+v", value.KPI)
	}
	if len(value.Codebases) != 1 || value.Codebases[0].Path != `D:\Work\Test` || value.Codebases[0].WriteRate != 0.5 {
		t.Fatalf("codebase join failed through tunnel: %+v", value.Codebases)
	}
	if len(value.Series.TokenRate) != 2 || queries.Load() != 22 || len(client.Status().Listeners) != 0 {
		t.Fatal("dashboard required local listeners or lost range data")
	}
	if got := conns.Load(); got == 0 || got > 6 {
		t.Fatalf("tunneled dashboard opened %d backend TCP connections; want 1..6", got)
	}
	cached, err := client.Dashboard("1h")
	if err != nil || !cached.UpdatedAt.Equal(value.UpdatedAt) || queries.Load() != 22 {
		t.Fatal("client core discarded the metrics cache")
	}
	waitFor(t, func() bool {
		clients := server.Clients()
		return clients[0].Connection.OpenStreams == 0 && clients[0].Connection.BytesIn > 0 && clients[0].Connection.BytesOut > 0
	})
	serverValue, err := server.Dashboard("1h")
	if err != nil || serverValue.KPI.ClientsOnline != 1 || serverValue.KPI.Chunks != 42 {
		t.Fatalf("server dashboard did not count gateway clients: %v, %+v", err, serverValue.KPI)
	}
	if err := server.SetClientEnabled(server.Clients()[0].Fingerprint, false); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathOffline)
	waitFor(t, func() bool { return !server.Clients()[0].Connection.Connected })
	after, err := server.Dashboard("1h")
	if err != nil || after.KPI.ClientsOnline != 0 || !after.UpdatedAt.Equal(serverValue.UpdatedAt) {
		t.Fatal("server cached the live client count")
	}
	started := time.Now()
	if _, err := client.Dashboard("1h"); !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("offline client returned cached success: %v", err)
	}
	if time.Since(started) > 250*time.Millisecond {
		t.Fatal("offline dashboard did not fail quickly")
	}
}

func TestDashboardUnknownPrometheusTarget(t *testing.T) {
	_, client := dashboardCores(t, "")
	value, err := client.Dashboard("1h")
	if !errors.Is(err, clientapp.ErrPrometheusTarget) || !strings.Contains(err.Error(), "server is too old or the prometheus target is missing") {
		t.Fatalf("unknown target error is unclear: %v", err)
	}
	if value.Sources.Prometheus || !strings.Contains(value.Errors["kpi.chunks"], "server is too old") {
		t.Fatalf("unknown target was not reported under query keys: %v", value.Errors)
	}
}

func TestDashboardReconnectDoesNotReuseSessionCache(t *testing.T) {
	prometheus, queries := dashboardPrometheus(t)
	_, client := dashboardCores(t, strings.TrimPrefix(prometheus.URL, "http://"))
	if _, err := client.Dashboard("1h"); err != nil {
		t.Fatal(err)
	}
	client.Stop()
	if _, err := client.Dashboard("1h"); !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("stopped client returned cached success: %v", err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathLAN)
	value, err := client.Dashboard("1h")
	if err != nil || value.KPI.Chunks != 42 || queries.Load() != 44 {
		t.Fatalf("reconnected client reused the old session cache: queries=%d, err=%v", queries.Load(), err)
	}
}

func TestDashboardWithoutSessionFailsQuickly(t *testing.T) {
	client, err := clientapp.Open(t.TempDir(), clientapp.Options{Protector: protector{}})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := client.Dashboard("1h"); !errors.Is(err, pathsel.ErrOffline) {
		t.Fatalf("unpaired dashboard error = %v", err)
	}
	if time.Since(started) > 250*time.Millisecond {
		t.Fatal("unpaired dashboard did not fail quickly")
	}
}

func TestStatusSamplesRTTOncePerPoll(t *testing.T) {
	prometheus, _ := dashboardPrometheus(t)
	_, client := dashboardCores(t, strings.TrimPrefix(prometheus.URL, "http://"))
	waitFor(t, func() bool { return client.Status().Connection.RTT > 0 })
	previous := client.Status()
	for range 65 {
		status := client.Status()
		if len(status.RTTSamplesMS) != min(len(previous.RTTSamplesMS)+1, 60) {
			t.Fatal("status did not record exactly one RTT sample per poll")
		}
		if status.RTTSamplesMS[len(status.RTTSamplesMS)-1] != float64(status.Connection.RTT)/float64(time.Millisecond) {
			t.Fatal("status history does not match the observed RTT")
		}
		previous = status
	}
	if len(previous.RTTSamplesMS) != 60 {
		t.Fatal("RTT history exceeded or did not reach 60 samples")
	}
}

func dashboardPrometheus(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	server, queries, _ := dashboardPrometheusWithConns(t)
	return server, queries
}

func dashboardPrometheusWithConns(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	queries := &atomic.Int64{}
	conns := &atomic.Int64{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries.Add(1)
		if request.URL.Path == "/api/v1/query_range" {
			io.WriteString(writer, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1796644770,"1"],[1796644800,"2"]]}]}}`)
			return
		}
		metric, value := `{}`, "42"
		switch request.URL.Query().Get("query") {
		case "max by (codebase_path, collection_name) (icontext_collection_rows)":
			metric = `{"codebase_path":"D:\\Work\\Test","collection_name":"test_collection"}`
		case "sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m]))":
			metric, value = `{"collection_name":"test_collection"}`, "0.5"
		}
		io.WriteString(writer, `{"status":"success","data":{"resultType":"vector","result":[{"metric":`+metric+`,"value":[1796644800,"`+value+`"]}]}}`)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server, queries, conns
}

func dashboardCores(t *testing.T, prometheusAddress string) (*serverapp.App, *clientapp.App) {
	t.Helper()
	server := openServer(t, t.TempDir())
	settings := server.Settings()
	settings.GatewayPort, settings.LANEnabled = freePort(t), false
	settings.Targets = map[string]string{}
	if prometheusAddress != "" {
		settings.Targets["prometheus"] = prometheusAddress
	}
	settings.Relay = config.Relay{Addr: "127.0.0.1", Port: 7000, Token: "fake-metrics-token", SecretKey: "fake-metrics-secret"}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	if err := server.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	pair, err := server.AddClient("metrics-client")
	if err != nil {
		t.Fatal(err)
	}
	client := pairedDashboardClient(t, pair, settings.GatewayPort)
	t.Cleanup(server.Stop)
	t.Cleanup(client.Stop)
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathLAN)
	return server, client
}

func pairedDashboardClient(t *testing.T, pair []byte, gatewayPort int) *clientapp.App {
	t.Helper()
	client, err := clientapp.Open(t.TempDir(), clientapp.Options{
		Protector: protector{},
		Discover:  func(context.Context, string, int) []netip.AddrPort { return nil },
		NewNetworkSource: func() (pathsel.NetworkChangeSource, error) {
			return &networkSource{make(chan struct{}, 1)}, nil
		},
		Listen: func(string, string) (net.Listener, error) {
			t.Error("dashboard opened a local listener")
			return nil, errors.New("unexpected local listener")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ImportPairing(pair); err != nil {
		t.Fatal(err)
	}
	settings := client.Settings()
	settings.Relay.Enabled = false
	settings.Listeners = map[string]config.Listener{}
	settings.ManualLANAddresses = []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(gatewayPort))}
	if err := client.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	return client
}

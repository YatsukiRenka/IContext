package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueryUsesInjectedHTTPClientWithoutProxy(t *testing.T) {
	var proxyCalls, dialCalls atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		proxyCalls.Add(1)
		writer.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	expression := `sum(metric{kind="A+B / C"})`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/prom/api/v1/query" || request.URL.Query().Get("query") != expression || request.URL.Query().Get("time") != "1796644800" {
			t.Errorf("wrong instant query: %s", request.URL)
		}
		io.WriteString(writer, vectorResponse("3.5"))
	}))
	defer server.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialCalls.Add(1)
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	client, err := NewClient(server.URL+"/prom/", &http.Client{Transport: transport, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	samples, err := client.Query(context.Background(), expression, fixtureTime)
	if err != nil || len(samples) != 1 || samples[0].Values[0][1] != 3.5 {
		t.Fatalf("injected query failed: %v, %v", samples, err)
	}
	if proxyCalls.Load() != 0 || dialCalls.Load() != 1 || transport.Proxy == nil {
		t.Fatal("query ignored injected dialer, used proxy, or mutated caller transport")
	}
}

func TestQueryReportsAPIAndDecodeFailures(t *testing.T) {
	for _, item := range []struct {
		name          string
		status        int
		body, message string
	}{
		{"api", 422, `{"status":"error","errorType":"execution","error":"fake failure"}`, "execution: fake failure"},
		{"http", 503, "unavailable", "HTTP status 503"},
		{"json", 200, "{broken", "decode Prometheus response"},
		{"type", 200, matrixResponse, "expected successful vector"},
		{"sample", 200, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[0,12]}]}}`, "invalid Prometheus sample"},
		{"value", 200, vectorResponse("invalid"), "invalid Prometheus sample value"},
	} {
		t.Run(item.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(item.status)
				io.WriteString(writer, item.body)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Query(context.Background(), "fake_metric", fixtureTime)
			requireErrorContains(t, err, item.message)
		})
	}
}

func TestDashboardEmptyAndNonFiniteSamplesStayJSONSafe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v1/query_range" {
			io.WriteString(writer, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1,"NaN"],[2,"+Inf"],[3,"-Inf"]]}]}}`)
			return
		}
		if strings.Contains(request.URL.Query().Get("query"), "histogram_quantile") {
			io.WriteString(writer, vectorResponse("NaN"))
			return
		}
		io.WriteString(writer, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, err := client.Dashboard(context.Background(), "1h")
	requireDashboard(t, value, err)
	data, err := json.Marshal(value)
	if err != nil || strings.Contains(string(data), "null") {
		t.Fatalf("empty dashboard is not JSON safe: %s, %v", data, err)
	}
	if !value.Sources.Prometheus || value.Sources.TEI || value.Sources.Milvus || value.KPI.LatencyP95Seconds != 0 {
		t.Fatal("empty metrics reported services online or nonfinite latency")
	}
	if len(value.Series.TokenRate) != 0 || len(value.Codebases) != 0 {
		t.Fatal("nonfinite or missing samples were retained")
	}
}

func TestQueryCancellationAndInvalidRangeArguments(t *testing.T) {
	client, count := newFixture(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Query(ctx, "fake_metric", fixtureTime); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query error = %v", err)
	}
	if _, err := client.QueryRange(context.Background(), "fake_metric", fixtureTime, fixtureTime, 0); err == nil {
		t.Fatal("range query accepted a zero step")
	}
	if _, err := client.QueryRange(context.Background(), "fake_metric", fixtureTime, fixtureTime.Add(-time.Second), time.Second); err == nil {
		t.Fatal("range query accepted an end before start")
	}
	if count.Load() != 0 {
		t.Fatal("invalid or canceled queries reached Prometheus")
	}
}

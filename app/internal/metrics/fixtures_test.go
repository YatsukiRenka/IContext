package metrics

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var fixtureTime = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

const (
	rowsResponse = `{"status":"success","data":{"resultType":"vector","result":[
        {"metric":{"codebase_path":"D:\\Work\\Z","collection_name":"collection_z"},"value":[1796644800,"20"]},
        {"metric":{"codebase_path":"D:\\Work\\A","collection_name":"collection_a"},"value":[1796644800,"11"]}]}}`
	ratesResponse = `{"status":"success","data":{"resultType":"vector","result":[
        {"metric":{"collection_name":"orphan"},"value":[1796644800,"99"]},
        {"metric":{"collection_name":"collection_a"},"value":[1796644800,"2.5"]}]}}`
	matrixResponse = `{"status":"success","data":{"resultType":"matrix","result":[
        {"metric":{},"values":[[1796644770,"1.5"],[1796644800,"2.5"]]}]}}`
)

func vectorResponse(value string) string {
	return fmt.Sprintf(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1796644800,%q]}]}}`, value)
}

func cannedResponse(request *http.Request) (string, bool) {
	if request.URL.Path == "/api/v1/query_range" {
		return matrixResponse, true
	}
	if request.URL.Path != "/api/v1/query" {
		return "", false
	}
	expression := request.URL.Query().Get("query")
	if expression == "max by (codebase_path, collection_name) (icontext_collection_rows)" {
		return rowsResponse, true
	}
	if expression == "sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m]))" {
		return ratesResponse, true
	}
	value, ok := scalarFixtures()[expression]
	return vectorResponse(value), ok
}

func scalarFixtures() map[string]string {
	values := map[string]string{
		`up{job="tei"}`: "1", `up{job="milvus"}`: "1",
		"count(icontext_collection_rows > 0)": "2", "sum(icontext_collection_rows)": "31",
		"sum(rate(te_request_input_length_sum[1m]))": "2.5", "sum(te_queue_size)": "0",
		"histogram_quantile(0.95, sum by (le) (rate(te_request_duration_bucket[5m])))":                   "0.25",
		"count(sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m])) > 0) or vector(0)": "1",
		`max(icontext_usage_total{kind="tokens"})`:                                                       "1234", `max(icontext_usage_total{kind="requests"})`: "20",
		`max(icontext_usage_total{kind="texts"})`: "50", `max(icontext_usage_total{kind="searches"})`: "7",
	}
	for _, value := range []string{"1h", "6h", "24h", "7d"} {
		values["sum(increase(milvus_proxy_insert_vectors_count["+value+"])) or vector(0)"] = "640"
		for kind, count := range map[string]string{"tokens": "4", "requests": "3", "searches": "2"} {
			metric := fmt.Sprintf(`icontext_usage_total{kind=%q}`, kind)
			values[fmt.Sprintf("max(max_over_time(%s[%s]) - min_over_time(%s[%s]))", metric, value, metric, value)] = count
		}
	}
	return values
}

func newFixture(t *testing.T, failedExpression string) (*Client, *atomic.Int64) {
	t.Helper()
	count := &atomic.Int64{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		count.Add(1)
		if request.URL.Query().Get("query") == failedExpression {
			writer.WriteHeader(http.StatusUnprocessableEntity)
			io.WriteString(writer, `{"status":"error","errorType":"execution","error":"fake query failure"}`)
			return
		}
		body, ok := cannedResponse(request)
		if !ok {
			t.Errorf("unexpected query: %s %s", request.URL.Path, request.URL.Query().Get("query"))
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(writer, body)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return fixtureTime }
	return client, count
}

func requireDashboard(t *testing.T, value Dashboard, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(value.Errors) != 0 {
		t.Fatalf("dashboard query errors: %v", value.Errors)
	}
}

func requireErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

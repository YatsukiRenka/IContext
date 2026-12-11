package metrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestDashboardRangesAndResolution(t *testing.T) {
	for _, item := range []struct {
		value                 string
		seconds, step, window int
	}{
		{"1h", 3600, 30, 40}, {"6h", 21600, 180, 190},
		{"24h", 86400, 720, 730}, {"7d", 604800, 5040, 5050},
	} {
		t.Run(item.value, func(t *testing.T) {
			var ranges atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != "/api/v1/query_range" {
					body, _ := cannedResponse(request)
					io.WriteString(writer, body)
					return
				}
				ranges.Add(1)
				writeRangeFixture(t, writer, request, item.seconds, item.step, item.window)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			value, err := client.Dashboard(context.Background(), item.value)
			requireDashboard(t, value, err)
			if value.KPI.ChunksRange != 640 {
				t.Fatalf("chunks written in %s = %g, want 640", item.value, value.KPI.ChunksRange)
			}
			if value.StepSeconds != item.step || ranges.Load() != 4 {
				t.Fatalf("step = %d, range queries = %d", value.StepSeconds, ranges.Load())
			}
			assertRangePoints(t, value.Series, item.seconds)
		})
	}
}

func assertRangePoints(t *testing.T, series Series, seconds int) {
	t.Helper()
	for _, points := range [][]Point{series.TokenRate, series.EmbedPerMin, series.SearchPerMin, series.InsertRate} {
		if len(points) != 121 || points[120][0]-points[0][0] != float64(seconds) {
			t.Fatalf("wrong point count or span: %d points", len(points))
		}
	}
}

func writeRangeFixture(t *testing.T, writer http.ResponseWriter, request *http.Request, seconds, step, window int) {
	t.Helper()
	parameters := request.URL.Query()
	start, startErr := strconv.ParseInt(parameters.Get("start"), 10, 64)
	end, endErr := strconv.ParseInt(parameters.Get("end"), 10, 64)
	if startErr != nil || endErr != nil || end-start != int64(seconds) || parameters.Get("step") != strconv.Itoa(step) {
		t.Errorf("range parameters = %v", parameters)
	}
	interval := fmt.Sprintf("%ds", window)
	expressions := []string{
		"sum(rate(te_request_input_length_sum[" + interval + "]))",
		"sum(rate(te_request_count[" + interval + "])) * 60",
		`sum(rate(milvus_proxy_req_count{function_name=~"Search|HybridSearch",status="total"}[` + interval + "])) * 60",
		"sum(rate(milvus_proxy_insert_vectors_count[" + interval + "]))",
	}
	if !slices.Contains(expressions, parameters.Get("query")) {
		t.Errorf("unexpected range query: %s", parameters.Get("query"))
	}
	var points [][2]any
	for at := start; at <= end; at += int64(step) {
		points = append(points, [2]any{at, "2.5"})
	}
	json.NewEncoder(writer).Encode(map[string]any{"status": "success", "data": map[string]any{
		"resultType": "matrix", "result": []any{map[string]any{"metric": map[string]string{}, "values": points}},
	}})
}

package metrics

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

var ErrInvalidRange = errors.New("metrics: range must be one of 1h, 6h, 24h, 7d")

type rangeSpec struct {
	duration time.Duration
	step     time.Duration
	window   time.Duration
}

type queryTask struct {
	key        string
	expression string
	ranged     bool
	apply      func([]Sample) error
}

type queryOutcome struct {
	task    queryTask
	samples []Sample
	err     error
}

func parseRange(value string) (rangeSpec, error) {
	durations := map[string]time.Duration{
		"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour,
	}
	duration, ok := durations[value]
	if !ok {
		return rangeSpec{}, fmt.Errorf("%w: %q", ErrInvalidRange, value)
	}
	step := duration / 120
	// Match Grafana rate intervals: overlap adjacent steps by one scrape.
	return rangeSpec{duration: duration, step: step, window: max(40*time.Second, step+10*time.Second)}, nil
}

func newDashboard(value string, step time.Duration, at time.Time) Dashboard {
	return Dashboard{
		Range: value, StepSeconds: int(step.Seconds()), UpdatedAt: at, KPI: KPI{ClientsOnline: -1},
		Series:    Series{TokenRate: []Point{}, EmbedPerMin: []Point{}, SearchPerMin: []Point{}, InsertRate: []Point{}},
		Codebases: []Codebase{}, Errors: make(map[string]string),
	}
}

func (client *Client) buildDashboard(ctx context.Context, value string, spec rangeSpec) (Dashboard, error) {
	at := client.now().UTC().Truncate(time.Second)
	dashboard := newDashboard(value, spec.step, at)
	rates := make(map[string]float64)
	tasks := dashboardQueries(&dashboard, spec, rates)
	err := client.collect(ctx, tasks, spec, &dashboard)
	for index := range dashboard.Codebases {
		codebase := &dashboard.Codebases[index]
		codebase.WriteRate = rates[codebase.Collection]
	}
	return dashboard, err
}

func (client *Client) collect(ctx context.Context, tasks []queryTask, spec rangeSpec, dashboard *Dashboard) error {
	results := make(chan queryOutcome, len(tasks))
	for _, task := range tasks {
		go func() {
			samples, err := client.runQuery(ctx, task, spec, dashboard.UpdatedAt)
			results <- queryOutcome{task: task, samples: samples, err: err}
		}()
	}
	var firstError error
	for range tasks {
		result := <-results
		err := result.err
		if err == nil {
			dashboard.Sources.Prometheus = true
			err = result.task.apply(result.samples)
		}
		if err != nil {
			dashboard.Errors[result.task.key] = err.Error()
			if firstError == nil {
				firstError = err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !dashboard.Sources.Prometheus {
		return fmt.Errorf("metrics: Prometheus unavailable: %w", firstError)
	}
	return nil
}

func (client *Client) runQuery(ctx context.Context, task queryTask, spec rangeSpec, at time.Time) ([]Sample, error) {
	if task.ranged {
		return client.QueryRange(ctx, task.expression, at.Add(-spec.duration), at, spec.step)
	}
	return client.Query(ctx, task.expression, at)
}

func dashboardQueries(dashboard *Dashboard, spec rangeSpec, rates map[string]float64) []queryTask {
	kpi := &dashboard.KPI
	tasks := []queryTask{
		sourceTask("tei", &dashboard.Sources.TEI), sourceTask("milvus", &dashboard.Sources.Milvus),
		scalarTask("codebases", "count(icontext_collection_rows > 0)", &kpi.Codebases),
		scalarTask("chunks", "sum(icontext_collection_rows)", &kpi.Chunks),
		// Chunks written in the range, counting rebuilds, like the other "this range" figures.
		scalarTask("chunks_range", "sum(increase(milvus_proxy_insert_vectors_count["+dashboard.Range+"])) or vector(0)", &kpi.ChunksRange),
		scalarTask("token_rate", "sum(rate(te_request_input_length_sum[1m]))", &kpi.TokenRate),
		scalarTask("queue", "sum(te_queue_size)", &kpi.Queue),
		scalarTask("latency_p95_seconds", "histogram_quantile(0.95, sum by (le) (rate(te_request_duration_bucket[5m])))", &kpi.LatencyP95Seconds),
		scalarTask("writing_codebases", "count(sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m])) > 0) or vector(0)", &kpi.WritingCodebases),
	}
	for _, item := range []struct {
		kind       string
		total      *float64
		rangeValue *float64
	}{
		{"tokens", &kpi.TokensTotal, &kpi.TokensRange},
		{"requests", &kpi.RequestsTotal, &kpi.RequestsRange},
		{"texts", &kpi.TextsTotal, nil},
		{"searches", &kpi.SearchesTotal, &kpi.SearchesRange},
	} {
		metric := fmt.Sprintf("icontext_usage_total{kind=%q}", item.kind)
		tasks = append(tasks, scalarTask(item.kind+"_total", "max("+metric+")", item.total))
		if item.rangeValue != nil {
			expression := fmt.Sprintf("max(max_over_time(%s[%s]) - min_over_time(%s[%s]))", metric, dashboard.Range, metric, dashboard.Range)
			tasks = append(tasks, scalarTask(item.kind+"_range", expression, item.rangeValue))
		}
	}
	tasks = append(tasks, seriesQueries(&dashboard.Series, spec)...)
	return append(tasks, codebaseTasks(dashboard, rates)...)
}

func scalarTask(key, expression string, destination *float64) queryTask {
	return queryTask{key: "kpi." + key, expression: expression, apply: func(samples []Sample) error {
		value, err := scalarValue(samples)
		if err == nil {
			*destination = value
		}
		return err
	}}
}

func scalarValue(samples []Sample) (float64, error) {
	if len(samples) > 1 {
		return 0, errors.New("metrics: expected at most one aggregated series")
	}
	if len(samples) == 0 || len(samples[0].Values) == 0 {
		return 0, nil
	}
	return samples[0].Values[0][1], nil
}

func sourceTask(job string, destination *bool) queryTask {
	return queryTask{key: "sources." + job, expression: fmt.Sprintf("up{job=%q}", job), apply: func(samples []Sample) error {
		for _, sample := range samples {
			if len(sample.Values) > 0 && sample.Values[0][1] > 0 {
				*destination = true
			}
		}
		return nil
	}}
}

func seriesQueries(series *Series, spec rangeSpec) []queryTask {
	window := fmt.Sprintf("%ds", int(spec.window.Seconds()))
	return []queryTask{
		seriesTask("token_rate", "sum(rate(te_request_input_length_sum["+window+"]))", &series.TokenRate),
		seriesTask("embed_per_min", "sum(rate(te_request_count["+window+"])) * 60", &series.EmbedPerMin),
		seriesTask("search_per_min", `sum(rate(milvus_proxy_req_count{function_name=~"Search|HybridSearch",status="total"}[`+window+"])) * 60", &series.SearchPerMin),
		seriesTask("insert_rate", "sum(rate(milvus_proxy_insert_vectors_count["+window+"]))", &series.InsertRate),
	}
}

func seriesTask(key, expression string, destination *[]Point) queryTask {
	return queryTask{key: "series." + key, expression: expression, ranged: true, apply: func(samples []Sample) error {
		if len(samples) > 1 {
			return errors.New("metrics: expected at most one aggregated series")
		}
		if len(samples) == 1 {
			*destination = slices.Clone(samples[0].Values)
		}
		return nil
	}}
}

func codebaseTasks(dashboard *Dashboard, rates map[string]float64) []queryTask {
	return []queryTask{
		{key: "codebases", expression: "max by (codebase_path, collection_name) (icontext_collection_rows)", apply: func(samples []Sample) error {
			for _, sample := range samples {
				if len(sample.Values) > 0 {
					dashboard.Codebases = append(dashboard.Codebases, Codebase{Path: sample.Metric["codebase_path"], Collection: sample.Metric["collection_name"], Chunks: sample.Values[0][1]})
				}
			}
			sort.Slice(dashboard.Codebases, func(left, right int) bool {
				a, b := dashboard.Codebases[left], dashboard.Codebases[right]
				if a.Path == b.Path {
					return a.Collection < b.Collection
				}
				return a.Path < b.Path
			})
			return nil
		}},
		{key: "codebases.write_rate", expression: "sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m]))", apply: func(samples []Sample) error {
			for _, sample := range samples {
				if len(sample.Values) > 0 {
					rates[sample.Metric["collection_name"]] = sample.Values[0][1]
				}
			}
			return nil
		}},
	}
}

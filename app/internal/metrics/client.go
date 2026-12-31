package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBaseURL  = "http://127.0.0.1:9090"
	RequestTimeout  = 5 * time.Second
	cacheTTL        = 5 * time.Second
	maxConcurrent   = 6
	maxResponseBody = 16 * 1024 * 1024
)

type Client struct {
	baseURL string
	http    *http.Client
	now     func() time.Time
	slots   chan struct{}
	mu      sync.Mutex
	cache   map[string]cachedDashboard
	pending map[string]*dashboardCall
}

type Sample struct {
	Metric map[string]string
	Values []Point
}

type apiResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string      `json:"resultType"`
		Result     []apiSample `json:"result"`
	} `json:"data"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
}

type apiSample struct {
	Metric map[string]string   `json:"metric"`
	Value  []json.RawMessage   `json:"value"`
	Values [][]json.RawMessage `json:"values"`
}

func NewClient(baseURL string, httpClient *http.Client) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	endpoint, err := url.Parse(baseURL)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return nil, errors.New("metrics: base URL must be an absolute HTTP or HTTPS URL")
	}
	if endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.User != nil {
		return nil, errors.New("metrics: base URL cannot contain credentials, query, or fragment")
	}
	client := localHTTPClient(httpClient)
	return &Client{
		baseURL: strings.TrimRight(endpoint.String(), "/"), http: client, now: time.Now,
		slots: make(chan struct{}, maxConcurrent), cache: make(map[string]cachedDashboard),
		pending: make(map[string]*dashboardCall),
	}, nil
}

func NewTransport() *http.Transport {
	return &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   false,
		MaxIdleConns:        maxConcurrent,
		MaxIdleConnsPerHost: maxConcurrent,
		MaxConnsPerHost:     maxConcurrent,
		IdleConnTimeout:     30 * time.Second,
	}
}

func (client *Client) CloseIdleConnections() {
	client.http.CloseIdleConnections()
}

func localHTTPClient(injected *http.Client) *http.Client {
	client := http.Client{Timeout: RequestTimeout}
	if injected != nil {
		client = *injected
	}
	if client.Timeout <= 0 {
		client.Timeout = RequestTimeout
	}
	if client.Transport == nil {
		client.Transport = NewTransport()
	} else if transport, ok := client.Transport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.Proxy = nil
		client.Transport = transport
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func (client *Client) Query(ctx context.Context, expression string, at time.Time) ([]Sample, error) {
	return client.query(ctx, "/api/v1/query", "vector", url.Values{
		"query": {expression}, "time": {timestamp(at)},
	})
}

func (client *Client) QueryRange(ctx context.Context, expression string, start, end time.Time, step time.Duration) ([]Sample, error) {
	if step <= 0 || end.Before(start) {
		return nil, errors.New("metrics: range query requires a positive step and end >= start")
	}
	return client.query(ctx, "/api/v1/query_range", "matrix", url.Values{
		"query": {expression}, "start": {timestamp(start)}, "end": {timestamp(end)},
		"step": {strconv.FormatFloat(step.Seconds(), 'f', -1, 64)},
	})
}

func timestamp(at time.Time) string {
	return strconv.FormatFloat(float64(at.UnixMilli())/1000, 'f', -1, 64)
}

func (client *Client) query(ctx context.Context, path, resultType string, parameters url.Values) ([]Sample, error) {
	select {
	case client.slots <- struct{}{}:
		defer func() { <-client.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.baseURL+path+"?"+parameters.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, err
	}
	limit := &io.LimitedReader{R: response.Body, N: maxResponseBody}
	defer func() {
		_, _ = io.Copy(io.Discard, limit)
		_ = response.Body.Close()
	}()
	var body apiResponse
	decodeErr := json.NewDecoder(limit).Decode(&body)
	if body.Status == "error" {
		return nil, fmt.Errorf("metrics: Prometheus %s: %s", body.ErrorType, body.Error)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metrics: Prometheus HTTP status %d", response.StatusCode)
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("metrics: decode Prometheus response: %w", decodeErr)
	}
	if body.Status != "success" || body.Data.ResultType != resultType {
		return nil, fmt.Errorf("metrics: expected successful %s response", resultType)
	}
	return decodeSamples(body.Data.Result, resultType)
}

func decodeSamples(raw []apiSample, resultType string) ([]Sample, error) {
	samples := make([]Sample, 0, len(raw))
	for _, item := range raw {
		values := item.Values
		if resultType == "vector" {
			values = [][]json.RawMessage{item.Value}
		}
		points, err := decodePoints(values)
		if err != nil {
			return nil, err
		}
		samples = append(samples, Sample{Metric: item.Metric, Values: points})
	}
	return samples, nil
}

func decodePoints(raw [][]json.RawMessage) ([]Point, error) {
	points := make([]Point, 0, len(raw))
	for _, pair := range raw {
		point, err := decodePoint(pair)
		if err != nil {
			return nil, err
		}
		// Prometheus emits NaN for idle histograms. Keep dashboard JSON finite.
		if !math.IsNaN(point[1]) && !math.IsInf(point[1], 0) {
			points = append(points, point)
		}
	}
	return points, nil
}

func decodePoint(pair []json.RawMessage) (Point, error) {
	var point Point
	var value string
	if len(pair) != 2 || json.Unmarshal(pair[0], &point[0]) != nil || json.Unmarshal(pair[1], &value) != nil {
		return point, errors.New("metrics: invalid Prometheus sample")
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return point, errors.New("metrics: invalid Prometheus sample value")
	}
	point[1] = number
	return point, nil
}

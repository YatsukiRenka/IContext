package serverapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"icontext/internal/config"
)

const (
	HealthTimeout       = 2 * time.Second
	maxMilvusHealthBody = 1024 * 1024
	maxTEIHealthBody    = 64 * 1024
)

type HealthCheck struct {
	Healthy   bool   `json:"healthy"`
	TCP       bool   `json:"tcp"`
	LastError string `json:"last_error"`
}

type Health struct {
	Milvus HealthCheck `json:"milvus"`
	TEI    HealthCheck `json:"tei"`
}

func newHealthHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   false,
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       HealthTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (app *App) CheckHealth(ctx context.Context) Health {
	return checkHealth(ctx, app.healthClient, app.Settings())
}

func checkHealth(ctx context.Context, client *http.Client, settings config.Server) Health {
	var health Health
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		health.Milvus = checkMilvus(ctx, client, settings.Targets["milvus"], settings.Milvus)
	}()
	go func() {
		defer wait.Done()
		health.TEI = checkTEI(ctx, client, settings.Targets["embed"])
	}()
	wait.Wait()
	return health
}

func checkMilvus(ctx context.Context, client *http.Client, address string, credentials config.MilvusCredentials) HealthCheck {
	ctx, cancel := context.WithTimeout(ctx, HealthTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return result(false, err, credentials.Password)
	}
	conn.Close()
	if credentials.User == "" || credentials.Password == "" {
		return result(true, errors.New("Milvus credentials are not configured"))
	}
	response, err := healthRequest(ctx, client, http.MethodPost, address, "/v2/vectordb/collections/list", credentials.User+":"+credentials.Password)
	if err != nil {
		return result(true, err, credentials.Password)
	}
	limit := &io.LimitedReader{R: response.Body, N: maxMilvusHealthBody}
	defer func() {
		_, _ = io.Copy(io.Discard, limit)
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		return result(true, fmt.Errorf("Milvus HTTP status %d", response.StatusCode))
	}
	var body struct {
		Code *int `json:"code"`
	}
	if err := json.NewDecoder(limit).Decode(&body); err != nil {
		return result(true, errors.New("Milvus returned an invalid health response"))
	}
	if body.Code == nil || *body.Code != 0 {
		return result(true, errors.New("Milvus health response code is not 0"))
	}
	return result(true, nil)
}

func checkTEI(ctx context.Context, client *http.Client, address string) HealthCheck {
	ctx, cancel := context.WithTimeout(ctx, HealthTimeout)
	defer cancel()
	response, err := healthRequest(ctx, client, http.MethodGet, address, "/health", "")
	if err != nil {
		return result(false, err)
	}
	defer drainAndClose(response.Body, maxTEIHealthBody)
	if response.StatusCode != http.StatusOK {
		return result(true, fmt.Errorf("TEI HTTP status %d", response.StatusCode))
	}
	return result(true, nil)
}

func healthRequest(ctx context.Context, client *http.Client, method, address, path, token string) (*http.Response, error) {
	if address == "" {
		return nil, errors.New("health target is not configured")
	}
	endpoint := url.URL{Scheme: "http", Host: address, Path: path}
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	return client.Do(request)
}

func drainAndClose(body io.ReadCloser, limit int64) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, limit))
	_ = body.Close()
}

func result(tcp bool, err error, secrets ...string) HealthCheck {
	check := HealthCheck{TCP: tcp, Healthy: err == nil}
	if err == nil {
		return check
	}
	check.LastError = err.Error()
	for _, secret := range secrets {
		if secret != "" {
			check.LastError = strings.ReplaceAll(check.LastError, secret, "[redacted]")
		}
	}
	return check
}

package clientapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"icontext/internal/metrics"
	"icontext/internal/pathsel"
	"icontext/internal/tunnel"
)

var ErrPrometheusTarget = errors.New("clientapp: server is too old or the prometheus target is missing")

func (app *App) Dashboard(value string) (metrics.Dashboard, error) {
	client, ctx, err := app.dashboardClient()
	if err != nil {
		return metrics.Dashboard{}, err
	}
	return client.Dashboard(ctx, value)
}

func (app *App) dashboardClient() (*metrics.Client, context.Context, error) {
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.run == nil || app.run.ctx.Err() != nil || app.run.manager == nil {
		return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
	}
	session, err := app.run.manager.Current()
	if err != nil {
		return nil, nil, fmt.Errorf("clientapp: dashboard: %w", pathsel.ErrOffline)
	}
	if app.metrics == nil || app.metricsSession != session {
		client, err := metrics.NewClient("http://prometheus", dashboardHTTPClient(session))
		if err != nil {
			return nil, nil, err
		}
		app.metrics, app.metricsSession = client, session
	}
	return app.metrics, app.run.ctx, nil
}

func dashboardHTTPClient(session *tunnel.Session) *http.Client {
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			stream, err := session.OpenContext(ctx, "prometheus")
			var openError *tunnel.OpenError
			if errors.As(err, &openError) && openError.Status == tunnel.StatusUnknownTarget {
				return nil, ErrPrometheusTarget
			}
			return stream, err
		},
	}
	return &http.Client{Transport: transport, Timeout: metrics.RequestTimeout}
}

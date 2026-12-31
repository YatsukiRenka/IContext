package serverapp

import (
	"context"
	"errors"
	"net"

	"icontext/internal/metrics"
)

func (app *App) Dashboard(value string) (metrics.Dashboard, error) {
	client, ctx, err := app.dashboardClient()
	if err != nil {
		return metrics.Dashboard{}, err
	}
	dashboard, err := client.Dashboard(ctx, value)
	dashboard.KPI.ClientsOnline = app.clientsOnline()
	dashboard.KPI.ClientsPaired = app.clientsPaired()
	return dashboard, err
}

func (app *App) dashboardClient() (*metrics.Client, context.Context, error) {
	app.mu.Lock()
	ctx := context.Background()
	if app.run != nil {
		ctx = app.run.ctx
	}
	address := app.settings.Targets["prometheus"]
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		app.mu.Unlock()
		return nil, ctx, errors.New("serverapp: prometheus target must use a loopback IP address and port")
	}
	var retired *metrics.Client
	if app.metrics == nil || app.metricsAddress != address {
		client, err := metrics.NewClient("http://"+address, nil)
		if err != nil {
			app.mu.Unlock()
			return nil, ctx, err
		}
		retired = app.metrics
		app.metrics, app.metricsAddress = client, address
	}
	client := app.metrics
	app.mu.Unlock()
	if retired != nil {
		retired.CloseIdleConnections()
	}
	return client, ctx, nil
}

func (app *App) clientsOnline() int {
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.run == nil {
		return 0
	}
	count := 0
	for _, client := range app.run.gateway.Snapshot() {
		if client.Connected {
			count++
		}
	}
	return count
}

func (app *App) clientsPaired() int {
	count := 0
	for _, client := range app.clients.List() {
		if client.Enabled {
			count++
		}
	}
	return count
}

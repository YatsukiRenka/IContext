package metrics

import (
	"context"
	"maps"
	"slices"
	"time"
)

type cachedDashboard struct {
	value     Dashboard
	expiresAt time.Time
}

type dashboardCall struct {
	done  chan struct{}
	value Dashboard
	err   error
}

func (client *Client) Dashboard(ctx context.Context, value string) (Dashboard, error) {
	spec, err := parseRange(value)
	if err != nil {
		return Dashboard{}, err
	}
	if err := ctx.Err(); err != nil {
		return Dashboard{}, err
	}
	client.mu.Lock()
	if cached, ok := client.cache[value]; ok && client.now().Before(cached.expiresAt) {
		client.mu.Unlock()
		return cloneDashboard(cached.value), nil
	}
	if call := client.pending[value]; call != nil {
		client.mu.Unlock()
		return call.wait(ctx)
	}
	call := &dashboardCall{done: make(chan struct{})}
	client.pending[value] = call
	client.mu.Unlock()

	dashboard, err := client.buildDashboard(ctx, value, spec)
	client.mu.Lock()
	call.value, call.err = dashboard, err
	if err == nil {
		client.cache[value] = cachedDashboard{value: dashboard, expiresAt: client.now().Add(cacheTTL)}
	}
	delete(client.pending, value)
	close(call.done)
	client.mu.Unlock()
	return cloneDashboard(dashboard), err
}

func (call *dashboardCall) wait(ctx context.Context) (Dashboard, error) {
	select {
	case <-call.done:
		return cloneDashboard(call.value), call.err
	case <-ctx.Done():
		return Dashboard{}, ctx.Err()
	}
}

func cloneDashboard(value Dashboard) Dashboard {
	value.Errors = maps.Clone(value.Errors)
	value.Codebases = slices.Clone(value.Codebases)
	value.Series.TokenRate = slices.Clone(value.Series.TokenRate)
	value.Series.EmbedPerMin = slices.Clone(value.Series.EmbedPerMin)
	value.Series.SearchPerMin = slices.Clone(value.Series.SearchPerMin)
	value.Series.InsertRate = slices.Clone(value.Series.InsertRate)
	return value
}

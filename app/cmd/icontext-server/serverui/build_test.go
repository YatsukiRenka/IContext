package serverui

import (
	"testing"

	"icontext/internal/registry"
	"icontext/internal/serverapp"
)

func TestClientBuildStatesIncludeOfflineAndUnstampedClients(t *testing.T) {
	for _, scenario := range []struct {
		client, server, state string
	}{
		{"20261208.010203", "20261208.010204", "available"},
		{"20261208.010204", "20261208.010204", "latest"},
		{"20261208.010205", "20261208.010204", "latest"},
		{"", "20261208.010204", "unknown"},
		{"20261208.010203", "", "unknown"},
	} {
		clients := []serverapp.Client{{Client: registry.Client{Name: "offline", BuildID: scenario.client, Enabled: true}}}
		view := clientViews(clients, false, scenario.server)[0]
		if view.Connected || view.BuildID != scenario.client || view.BuildState != scenario.state {
			t.Fatalf("client=%q server=%q mapped to %+v", scenario.client, scenario.server, view)
		}
	}
}

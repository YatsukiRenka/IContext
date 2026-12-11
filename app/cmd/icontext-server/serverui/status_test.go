package serverui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/registry"
	"icontext/internal/relay"
	"icontext/internal/serverapp"
	"icontext/internal/tunnel"
)

func healthyStatus() serverapp.Status {
	return serverapp.Status{
		Running: true, ServerID: "0123456789abcdef", GatewayAddress: "0.0.0.0:27200",
		LANEnabled: true, LANListening: true, Discovering: true,
		Relay:  relay.Status{Running: true, LoggedIn: true},
		Health: serverapp.Health{Milvus: serverapp.HealthCheck{Healthy: true, TCP: true}, TEI: serverapp.HealthCheck{Healthy: true, TCP: true}},
	}
}

func TestStatusMapsEveryServiceAndOverallState(t *testing.T) {
	service, core, _, _ := testService(t)
	core.status = healthyStatus()
	view := service.Status()
	if view.State != "ok" || view.ShortID != "01234567" || view.ServerID != core.status.ServerID || view.Version != "test-version" {
		t.Fatalf("wrong header: %+v", view)
	}
	if len(view.Services) != 4 || view.Services[0].Address != "127.0.0.1:19530" || view.Services[3].Address != "0.0.0.0:27200" {
		t.Fatal("service rows lost configured addresses")
	}
	for _, row := range view.Services {
		if row.State != "ok" {
			t.Errorf("healthy service displayed incorrectly: %+v", row)
		}
	}
	core.status.Health.Milvus.Healthy = false
	if view = service.Status(); view.State != "degraded" || view.Services[0].Detail != "health_tcp" {
		t.Fatal("Milvus REST failure not degraded")
	}
	core.status = healthyStatus()
	core.status.Health.TEI.Healthy = false
	if service.Status().State != "degraded" {
		t.Fatal("TEI failure not degraded")
	}
	core.status = healthyStatus()
	core.status.Relay.LoggedIn = false
	if service.Status().State != "degraded" {
		t.Fatal("relay login failure not degraded")
	}
	core.status.Running = false
	if service.Status().State != "offline" {
		t.Fatal("stopped gateway not offline")
	}
}

func TestStatusHandlesDisabledServicesAndRedactsHoverErrors(t *testing.T) {
	service, core, _, _ := testService(t)
	core.settings.Relay.Enabled, core.settings.LANEnabled = false, false
	core.status = healthyStatus()
	core.status.LANEnabled = false
	core.status.Health.Milvus.LastError = "fake-password rejected"
	core.status.Relay.LastError = "fake-token fake-secret"
	core.status.LastError = "fake-server-private-key"
	view := service.Status()
	if view.Services[2].State != "disabled" || view.Services[3].State != "disabled" || view.Services[3].Address != "" {
		t.Fatal("disabled service is shown as listening")
	}
	data, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"fake-password", "fake-token", "fake-secret", "fake-server-private-key"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("hover error exposed a secret")
		}
	}
}

func TestStatusClientColumnsPreserveTrafficAndLatestSeen(t *testing.T) {
	service, core, _, _ := testService(t)
	seen := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	core.clients = []serverapp.Client{
		{Client: registry.Client{Name: "zulu", Fingerprint: "z", Enabled: false}},
		{Client: registry.Client{Name: "Alpha", Fingerprint: "a", Enabled: true, LastSeen: seen.Add(-time.Hour)}, Connection: tunnel.ClientSnapshot{Connected: true, Path: "lan", RemoteAddr: "192.0.2.1:50000", RTT: 2400 * time.Microsecond, RTTMeasured: true, OpenStreams: 3, BytesIn: 1024, BytesOut: 2048, LastSeen: seen}},
	}
	views := service.Status().Clients
	client := views[0]
	if client.Name != "Alpha" || !client.Connected || client.Path != "lan" || client.Streams != 3 || client.BytesUp != 1024 || client.BytesDown != 2048 {
		t.Fatalf("incorrect client columns: %+v", client)
	}
	if client.LastSeen == nil || !client.LastSeen.Equal(seen) || client.RTTMillis == nil || *client.RTTMillis != 2.4 {
		t.Fatal("last seen or measured RTT misrepresented")
	}
	if views[1].Enabled || views[1].Connected || views[1].LastSeen != nil || views[1].RTTMillis != nil {
		t.Fatal("disabled or never-seen client misrepresented")
	}
	core.status.Running = false
	client = service.Status().Clients[0]
	if client.Connected || client.Path != "" || client.RTTMillis != nil || client.Streams != 0 || client.BytesDown != 2048 {
		t.Fatal("offline client retains live state or loses traffic totals")
	}
}

func TestStatusClientRTTUnavailableUntilMeasured(t *testing.T) {
	clients := []serverapp.Client{{
		Client:     registry.Client{Name: "waiting", Enabled: true},
		Connection: tunnel.ClientSnapshot{Connected: true},
	}}
	view := clientViews(clients, true, "")[0]
	if !view.Connected || view.RTTMillis != nil {
		t.Fatalf("unmeasured RTT represented as a measurement: %+v", view)
	}
	clients[0].Connection.RTTMeasured = true
	view = clientViews(clients, true, "")[0]
	if view.RTTMillis == nil || *view.RTTMillis != 0 {
		t.Fatalf("zero-duration RTT measurement discarded: %+v", view)
	}
}

func TestBlankConfigHasNoInventedAddressesOrCredentials(t *testing.T) {
	service, core, _, _ := testService(t)
	core.settings = config.DefaultServer()
	core.status = serverapp.Status{}
	view := service.Status()
	if view.State != "offline" || view.ShortID != "" || view.Services[2].Address != "" || len(view.Clients) != 0 {
		t.Fatalf("blank state invented data: %+v", view)
	}
}

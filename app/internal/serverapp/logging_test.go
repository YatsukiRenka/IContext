package serverapp

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/tunnel"
)

type logProtector struct{}

func (logProtector) Protect(data []byte) ([]byte, error)   { return bytes.Clone(data), nil }
func (logProtector) Unprotect(data []byte) ([]byte, error) { return bytes.Clone(data), nil }

func TestCoreLogsAuthorizationAndSettingsWithoutValues(t *testing.T) {
	var output bytes.Buffer
	app, err := Open(t.TempDir(), Options{Protector: logProtector{}, Log: func(line string) { fmt.Fprintln(&output, line) }})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Relay.Addr, settings.Relay.Port = "127.0.0.1", 7000
	settings.Relay.Token, settings.Relay.SecretKey = "fake-config-token", "fake-config-secret"
	settings.Milvus = config.MilvusCredentials{User: "fake-config-user", Password: "fake-config-password"}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddClient("laptop"); err != nil {
		t.Fatal(err)
	}
	fingerprint := app.Clients()[0].Fingerprint
	for _, enabled := range []bool{false, false, true, true} {
		if err := app.SetClientEnabled(fingerprint, enabled); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.RemoveClient(fingerprint); err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{"settings saved", `client added name="laptop"`, `client disabled name="laptop"`, `client enabled name="laptop"`, `client removed name="laptop"`} {
		if strings.Count(output.String(), message) != 1 {
			t.Fatalf("expected one %q event", message)
		}
	}
	for _, secret := range []string{settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password, settings.Milvus.User, settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM} {
		if strings.Contains(output.String(), secret) {
			t.Fatal("administrative log exposed configuration values")
		}
	}
}

func TestHealthAndClientTransitionsIgnoreTrafficAndRTT(t *testing.T) {
	var lines []string
	events := applog.NewRecorder(func(line string) { lines = append(lines, line) })
	events.Remember("fake-token")
	run := &runtime{events: events}
	health := Health{Milvus: HealthCheck{Healthy: true, TCP: true}, TEI: HealthCheck{Healthy: true, TCP: true}}
	run.logHealth(health)
	run.logHealth(health)
	health.TEI = HealthCheck{LastError: "failure fake-token"}
	run.logHealth(health)
	run.logHealth(health)
	observe := clientTransitions(events)
	client := tunnel.ClientSnapshot{Fingerprint: "fake-fingerprint", Name: "laptop", Connected: true, Path: "relay", RemoteAddr: "127.0.0.1:4000"}
	observe(client)
	client.BytesIn, client.OpenStreams, client.RTT = 10, 1, 20
	observe(client)
	client.Path, client.RemoteAddr = "lan", "192.0.2.1:4001"
	observe(client)
	observe(client)
	client.Connected = false
	observe(client)
	observe(client)
	if len(lines) != 6 {
		t.Fatalf("expected six transitions, got %d", len(lines))
	}
	for index, want := range []string{"health milvus healthy=true", "health TEI healthy=true", "health TEI healthy=false", `client connected name="laptop" path=relay remote=127.0.0.1:4000`, `client path changed name="laptop" path=lan remote=192.0.2.1:4001`, `client disconnected name="laptop" path=lan remote=192.0.2.1:4001`} {
		if !strings.Contains(lines[index], want) {
			t.Fatalf("transition %d missing %q", index, want)
		}
	}
	if strings.Contains(strings.Join(lines, "\n"), "fake-token") {
		t.Fatal("health error exposed a secret")
	}
}

func TestEmbeddingAPIKeyRedactionPreservesLocalTEI(t *testing.T) {
	var output bytes.Buffer
	app := &App{events: applog.NewRecorder(func(line string) { fmt.Fprintln(&output, line) })}
	settings := config.DefaultServer()
	for _, apiKey := range []string{"", "local-tei", "custom-embedding-api-key"} {
		settings.Embedding.APIKey = apiKey
		app.rememberSecrets(settings)
	}
	app.events.Print("embedding custom-embedding-api-key local-tei")
	if strings.Contains(output.String(), "custom-embedding-api-key") || !strings.Contains(output.String(), "[redacted]") || !strings.Contains(output.String(), "local-tei") {
		t.Fatal("server log exposed custom embedding key or redacted the public marker")
	}
}

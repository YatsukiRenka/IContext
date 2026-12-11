package serverui

import (
	"bytes"
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"icontext/internal/config"
	"icontext/internal/metrics"
	"icontext/internal/registry"
	"icontext/internal/serverapp"
)

type fakeCore struct {
	mu             sync.Mutex
	settings       config.Server
	status         serverapp.Status
	clients        []serverapp.Client
	startErr       error
	updateErr      error
	addErr         error
	enableErr      error
	removeErr      error
	starts         int
	stops          int
	updates        int
	adds           int
	removed        []string
	enabledID      string
	enabled        bool
	startCtx       context.Context
	dashboard      metrics.Dashboard
	dashboardErr   error
	dashboardRange string
}

func (core *fakeCore) Dashboard(value string) (metrics.Dashboard, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.dashboardRange = value
	return core.dashboard, core.dashboardErr
}

func (core *fakeCore) Settings() config.Server {
	core.mu.Lock()
	defer core.mu.Unlock()
	return config.CloneServer(core.settings)
}

func (core *fakeCore) Status() serverapp.Status {
	core.mu.Lock()
	defer core.mu.Unlock()
	return core.status
}

func (core *fakeCore) Start(ctx context.Context) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.starts++
	core.startCtx = ctx
	if core.startErr == nil {
		core.status.Running = true
	}
	return core.startErr
}

func (core *fakeCore) Stop() {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.stops++
	core.status.Running = false
}

func (core *fakeCore) UpdateSettings(next config.Server) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.updates++
	if core.updateErr == nil {
		core.settings = config.CloneServer(next)
	}
	return core.updateErr
}

func (core *fakeCore) Clients() []serverapp.Client {
	core.mu.Lock()
	defer core.mu.Unlock()
	return append([]serverapp.Client{}, core.clients...)
}

func (core *fakeCore) AddClient(name string) ([]byte, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.adds++
	if core.addErr != nil {
		return nil, core.addErr
	}
	core.clients = append(core.clients, serverapp.Client{Client: registry.Client{Name: name, Fingerprint: strings.Repeat("f", 64), Enabled: true}})
	return []byte("fake-pairing-private-material"), nil
}

func (core *fakeCore) SetClientEnabled(fingerprint string, enabled bool) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.enabledID, core.enabled = fingerprint, enabled
	return core.enableErr
}

func (core *fakeCore) RemoveClient(fingerprint string) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.removed = append(core.removed, fingerprint)
	if core.removeErr != nil {
		return core.removeErr
	}
	for index, client := range core.clients {
		if client.Fingerprint == fingerprint {
			core.clients = append(core.clients[:index], core.clients[index+1:]...)
			break
		}
	}
	return nil
}

type fakeDesktop struct {
	path             string
	dialogErr        error
	writeErr         error
	autostartReadErr error
	autostartSetErr  error
	actionErr        error
	filename         string
	writtenPath      string
	writtenData      []byte
	autostart        bool
	autostartChanges []bool
	firewallPorts    []int
	url              string
	directory        string
}

func (desktop *fakeDesktop) PairingPath(filename string) (string, error) {
	desktop.filename = filename
	return desktop.path, desktop.dialogErr
}

func (desktop *fakeDesktop) WritePairing(path string, data []byte) error {
	desktop.writtenPath, desktop.writtenData = path, bytes.Clone(data)
	return desktop.writeErr
}

func (desktop *fakeDesktop) AutostartEnabled() (bool, error) {
	return desktop.autostart, desktop.autostartReadErr
}

func (desktop *fakeDesktop) SetAutostart(enabled bool) error {
	desktop.autostartChanges = append(desktop.autostartChanges, enabled)
	if desktop.autostartSetErr == nil {
		desktop.autostart = enabled
	}
	return desktop.autostartSetErr
}

func (desktop *fakeDesktop) AllowLAN(gatewayPort, discoveryPort int) error {
	desktop.firewallPorts = []int{gatewayPort, discoveryPort}
	return desktop.actionErr
}

func (desktop *fakeDesktop) OpenURL(url string) error {
	desktop.url = url
	return desktop.actionErr
}

func (desktop *fakeDesktop) OpenDirectory(path string) error {
	desktop.directory = path
	return desktop.actionErr
}

func testService(t *testing.T) (*Service, *fakeCore, *fakeDesktop, *bytes.Buffer) {
	t.Helper()
	settings := config.DefaultServer()
	settings.Relay = config.Relay{Addr: "127.0.0.1", Port: 7000, Enabled: true, Token: "fake-token", SecretKey: "fake-secret", ProxyName: "existing-proxy"}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	settings.Embedding.APIKey = "fake-embedding-secret"
	settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM = "fake-ca-private-key", "fake-server-private-key"
	core := &fakeCore{settings: settings, status: serverapp.Status{ServerID: "0123456789abcdef", Running: true}}
	desktop := &fakeDesktop{path: filepath.Join(t.TempDir(), "laptop.icontext-pair")}
	output := &bytes.Buffer{}
	service := newService(core, desktop, log.New(output, "", 0), filepath.Join(t.TempDir(), "server.log"), "test-version")
	return service, core, desktop, output
}

func updateFor(settings config.Server) SettingsUpdate {
	return SettingsUpdate{
		Language: settings.Language, EmbeddingProvider: settings.Embedding.Provider, EmbeddingModel: settings.Embedding.Model, EmbeddingBaseURL: settings.Embedding.BaseURL, EmbeddingBatchSize: settings.Embedding.BatchSize, CustomExtensions: settings.Embedding.CustomExtensions, MCPPackage: settings.Embedding.MCPPackage,
		GatewayPort: settings.GatewayPort, LANEnabled: settings.LANEnabled, DiscoveryPort: settings.DiscoveryPort,
		RelayAddr: settings.Relay.Addr, RelayPort: settings.Relay.Port, RelayEnabled: settings.Relay.Enabled,
		MilvusUser: settings.Milvus.User, Autostart: settings.Autostart,
	}
}

func assertFailure(t *testing.T, result Result, code string) {
	t.Helper()
	if result.OK || result.Cancelled || result.Code != code {
		t.Fatalf("unexpected result: %+v", result)
	}
}

var fakeError = errors.New("fake operation failed")

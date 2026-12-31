package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/mcpreg"
	"icontext/internal/metrics"
	"icontext/internal/pathsel"
	"icontext/internal/relay"
	"icontext/internal/update"
)

type fakeCore struct {
	updateOffer                                        update.Manifest
	updateOffered                                      bool
	updateData                                         []byte
	updateChecks, updateDownloads                      int
	checkUpdateErr, downloadUpdateErr, updateResultErr error
	sessionEvents                                      chan struct{}
	checkedUpdate                                      chan struct{}
	mu                                                 sync.Mutex
	settings                                           config.Client
	status                                             clientapp.Status
	imported                                           []byte
	updates                                            []config.Client
	starts                                             int
	stopped                                            bool
	startErr, updateErr, importErr                     error
	dashboard                                          metrics.Dashboard
	dashboardErr                                       error
	dashboardRange                                     string
	codebases                                          []metrics.Codebase
	codebasesErr                                       error
	codebasesCalls                                     int
	codebasesFn                                        func(context.Context) ([]metrics.Codebase, error)
}

func (core *fakeCore) CheckUpdate(context.Context, string) (update.Manifest, bool, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.updateChecks++
	if core.checkedUpdate != nil {
		select {
		case core.checkedUpdate <- struct{}{}:
		default:
		}
	}
	return core.updateOffer, core.updateOffered, core.checkUpdateErr
}
func (core *fakeCore) SessionChanges() <-chan struct{} { return core.sessionEvents }

func (core *fakeCore) DownloadUpdate(_ context.Context, _ string, _ update.Manifest, path string, progress update.Progress) error {
	core.mu.Lock()
	core.updateDownloads++
	data, err := append([]byte{}, core.updateData...), core.downloadUpdateErr
	core.mu.Unlock()
	if err != nil {
		return err
	}
	if progress != nil {
		progress(25)
	}
	if err := os.WriteFile(path, data, 0700); err != nil {
		return err
	}
	if progress != nil {
		progress(100)
	}
	return nil
}

func (core *fakeCore) RecordUpdateResult(failed, reason, updated string) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.updateResultErr != nil {
		return core.updateResultErr
	}
	core.settings.FailedUpdateBuild, core.settings.FailedUpdateError, core.settings.UpdatedBuildID = failed, reason, updated
	return nil
}

func (core *fakeCore) Dashboard(value string) (metrics.Dashboard, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.dashboardRange = value
	return core.dashboard, core.dashboardErr
}

func (core *fakeCore) CodebaseInventory(ctx context.Context) ([]metrics.Codebase, error) {
	core.mu.Lock()
	core.codebasesCalls++
	fn := core.codebasesFn
	rows := append([]metrics.Codebase{}, core.codebases...)
	err := core.codebasesErr
	core.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return rows, err
}

func (core *fakeCore) Settings() config.Client {
	core.mu.Lock()
	defer core.mu.Unlock()
	return config.CloneClient(core.settings)
}

func (core *fakeCore) Status() clientapp.Status {
	core.mu.Lock()
	defer core.mu.Unlock()
	return core.status
}

func (core *fakeCore) Start(context.Context) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.starts++
	if core.startErr == nil {
		core.status.Running = true
	}
	return core.startErr
}

func (core *fakeCore) Stop() {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.stopped, core.status.Running = true, false
}

func (core *fakeCore) UpdateSettings(settings config.Client) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.updates = append(core.updates, config.CloneClient(settings))
	if core.updateErr == nil {
		core.settings = config.CloneClient(settings)
	}
	return core.updateErr
}

func (core *fakeCore) RememberFolder(path string) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.updateErr != nil {
		return core.updateErr
	}
	core.settings.LastFolder = path
	return nil
}

func (core *fakeCore) ImportPairing(data []byte) error {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.imported = append([]byte(nil), data...)
	if core.importErr == nil {
		core.status.Paired, core.settings.ServerID = true, "fake-imported-id"
	}
	return core.importErr
}

type fakeMCP struct {
	status                 mcpreg.Status
	registered             *config.Client
	removed                bool
	registerErr, removeErr error
}

func (mcp *fakeMCP) Register(_ context.Context, settings config.Client) error {
	mcp.registered = &settings
	return mcp.registerErr
}

func (mcp *fakeMCP) Remove(context.Context) error {
	mcp.removed = true
	if mcp.removeErr == nil {
		mcp.status = mcpreg.Status{State: mcpreg.Missing}
	}
	return mcp.removeErr
}

func (mcp *fakeMCP) Check(config.Client) mcpreg.Status {
	status := mcp.status
	if status.State == mcpreg.Connected || status.State == mcpreg.Failed {
		status.State = mcpreg.Registered
	}
	status.Connected = false
	return status
}

func (mcp *fakeMCP) CheckConnection(context.Context) mcpreg.Status { return mcp.status }

type fakeAutostart struct {
	command        string
	enabled        string
	disabled       bool
	getErr, setErr error
}

func (autostart *fakeAutostart) Get() (string, error) { return autostart.command, autostart.getErr }
func (autostart *fakeAutostart) Enable(executable string) error {
	autostart.enabled = executable
	return autostart.setErr
}
func (autostart *fakeAutostart) Disable() error {
	autostart.disabled = true
	return autostart.setErr
}

func fakeClientService() (*ClientService, *fakeCore, *fakeMCP, *fakeAutostart, *fakeMigration) {
	settings := config.DefaultClient()
	settings.ServerID = "fake-server-id"
	settings.CACertPEM, settings.ClientCertPEM, settings.ClientKeyPEM = "fake-ca", "fake-cert", "fake-private-key"
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	settings.Embedding.APIKey = "fake-embedding-api-key"
	settings.Relay = config.Relay{Enabled: true, Addr: "127.0.0.1", Port: 7000, Token: "fake-relay-token", SecretKey: "fake-stcp-secret"}
	core := &fakeCore{settings: settings, status: clientapp.Status{
		Running: true, Paired: true, ServerID: settings.ServerID,
		Connection: pathsel.Status{Path: pathsel.PathLAN, Address: "192.0.2.1:27200", RTT: 2500 * time.Microsecond},
		Relay:      relay.Status{Running: true, LoggedIn: true, LoginKnown: true},
		Listeners: map[string]clientapp.ListenerStatus{
			"milvus": {Port: 19530, Enabled: true, Listening: true},
			"embed":  {Port: 8081, Enabled: true, Listening: true},
		},
	}}
	mcp := &fakeMCP{status: mcpreg.Status{State: mcpreg.Connected, Registered: true, Connected: true}}
	autostart := &fakeAutostart{}
	migration := &fakeMigration{}
	service := newClientService(serviceOptions{
		core: core, mcp: mcp, migration: migration, autostart: autostart,
		executable:  `E:\portable\icontext-client.exe`,
		pickPairing: func() ([]byte, error) { return []byte("fake-pairing-file"), nil },
		readLogs:    func() ([]string, error) { return []string{"fake-log"}, nil },
		openData:    func() error { return nil },
	})
	return service, core, mcp, autostart, migration
}

func TestMCPActionsAreLoggedWithoutSecrets(t *testing.T) {
	service, core, mcp, _, _ := fakeClientService()
	var lines []string
	service.options.log = func(line string) { lines = append(lines, line) }
	if result := service.RegisterMCP(t.Context()); !result.OK {
		t.Fatal(result.Error)
	}
	if result := service.RemoveMCP(t.Context()); !result.OK {
		t.Fatal(result.Error)
	}
	mcp.registerErr = errors.New("registration failure " + core.settings.Relay.Token + " " + core.settings.Milvus.Password)
	mcp.removeErr = errors.New("removal failure " + core.settings.ClientKeyPEM)
	service.RegisterMCP(t.Context())
	service.RemoveMCP(t.Context())
	joined := strings.Join(lines, "\n")
	for _, message := range []string{"MCP registration updated", "MCP registration removed", "MCP register failed", "MCP remove failed"} {
		if strings.Count(joined, message) != 1 {
			t.Fatalf("missing or duplicated MCP event %q", message)
		}
	}
	assertNoSecrets(t, joined, core.settings)
}

func TestClientLogRedactsPEMLinesAndPreviousSecrets(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	key := "-----BEGIN PRIVATE KEY-----\nFakeClientPrivatePayload\n-----END PRIVATE KEY-----"
	core.settings.ClientKeyPEM = key
	var lines []string
	service.options.log = func(line string) { lines = append(lines, line) }
	service.note("operation failed " + key + " " + core.settings.Relay.Token)
	core.settings.Relay.Token = "fake-replacement-token"
	service.note("operation failed " + core.settings.Relay.Token)
	service.options.readLogs = func() ([]string, error) {
		return []string{"FakeClientPrivatePayload", "fake-relay-token", "fake-replacement-token"}, nil
	}
	view := service.Logs()
	joined := strings.Join(append(lines, view.Lines...), "\n")
	for _, secret := range []string{key, "FakeClientPrivatePayload", "fake-relay-token", "fake-replacement-token"} {
		if strings.Contains(joined, secret) {
			t.Fatal("client log exposed a PEM line or replaced secret")
		}
	}
}

func TestBoundStatusUsesFakeCoreAndRedactsErrors(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	service.mcp = mcpreg.Status{State: mcpreg.Connected, Registered: true, Connected: true}
	core.status.LAN.LastError = "fake-password fake-private-key"
	core.status.Relay.LastError = "fake-relay-token fake-stcp-secret"
	core.status.Connection = pathsel.Status{Path: pathsel.PathRelay, RTT: 12 * time.Millisecond}
	status := service.Status()
	if !status.Paired || status.Path != "relay" || status.RTTMS != 12 || status.Tray != "ok" || status.ServerID != core.settings.ServerID {
		t.Fatalf("status = %+v", status)
	}
	if status.Relay.State != "ready" || len(status.Listeners) != 2 || status.Listeners[0].Target != "milvus" || !status.Listeners[0].Listening {
		t.Fatalf("status = %+v", status)
	}
	assertNoSecrets(t, status, core.settings)
}

func TestBoundStatusShowsConflictsAndTrayStates(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	core.status.Running = false
	core.status.Connection = pathsel.Status{Path: pathsel.PathOffline, LastError: "fake path failure"}
	core.status.Listeners["embed"] = clientapp.ListenerStatus{Port: 8081, Enabled: true}
	service.migration = MigrationStatus{Checked: true, Conflicts: []PortConflict{{Target: "embed", Port: 8081, PID: 44}}}
	status := service.Status()
	if status.Tray != "offline" || !strings.Contains(status.Listeners[1].LastError, "process 44") || status.LAN.State != "missing" {
		t.Fatalf("status = %+v", status)
	}
	core.status.Running, core.status.Connecting = true, true
	if status := service.Status(); status.Tray != "degraded" || !status.Connecting {
		t.Fatalf("connecting = %+v", status)
	}
	core.settings.Relay.Enabled = false
	core.settings.Listeners["grafana"] = config.Listener{Port: 3001, Enabled: true}
	status = service.Status()
	if status.Relay.State != "disabled" || len(status.Listeners) != 3 || status.Listeners[2].Address != "127.0.0.1:3001" {
		t.Fatalf("settings not reflected: %+v", status)
	}
}

func TestBoundSettingsShowsOnlyEditableValues(t *testing.T) {
	service, core, _, autostart, _ := fakeClientService()
	autostart.command = "fake-run-command"
	response := service.Settings()
	if !response.Settings.Autostart || response.Settings.MilvusPort != 19530 || !response.Settings.RelayEnabled || response.Error != "" {
		t.Fatalf("settings = %+v", response)
	}
	assertNoSecrets(t, response, core.settings)
	data, _ := json.Marshal(response)
	for _, forbidden := range []string{"fake-ca", "fake-cert", "fake-user", "fake-embedding-api-key", "token", "password", "cert_pem"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("settings expose %q", forbidden)
		}
	}
	autostart.getErr = errors.New("fake registry denied")
	if response := service.Settings(); response.Error == "" {
		t.Fatal("autostart inspection failure hidden")
	}
}

func TestBoundSaveSettingsPreservesIdentityAndSecrets(t *testing.T) {
	service, core, _, autostart, _ := fakeClientService()
	previous := core.Settings()
	view := settingsView(previous)
	view.ManualLANAddresses = []string{" 192.0.2.1:27200 ", "", "gateway.test:27200"}
	view.MilvusPort, view.EmbeddingPort, view.GrafanaPort = 19531, 18081, 3001
	view.GrafanaEnabled, view.Autostart, view.RelayEnabled = true, true, false
	view.Language = config.LanguageEN
	view.EmbeddingProvider, view.EmbeddingModel, view.EmbeddingBaseURL = "OpenAI-compatible", "text-embedding-3-small", "https://embed.example/v1"
	view.EmbeddingBatchSize, view.CustomExtensions, view.MCPPackage = 24, ".go,.ts", "@example/context-mcp"
	if result := service.SaveSettings(view); !result.OK {
		t.Fatalf("save = %+v", result)
	}
	next := core.Settings()
	if next.ClientKeyPEM != previous.ClientKeyPEM || next.Milvus != previous.Milvus || next.Relay.Token != previous.Relay.Token || next.CACertPEM != previous.CACertPEM || next.Embedding.APIKey != previous.Embedding.APIKey {
		t.Fatal("settings edit replaced credentials or identity")
	}
	if next.Listeners["milvus"].Port != 19531 || !next.Listeners["grafana"].Enabled || next.Relay.Enabled || autostart.enabled != service.options.executable {
		t.Fatalf("settings = %+v", settingsView(next))
	}
	if !reflect.DeepEqual(next.ManualLANAddresses, []string{"192.0.2.1:27200", "gateway.test:27200"}) {
		t.Fatalf("manual addresses = %v", next.ManualLANAddresses)
	}
	if next.Language != config.LanguageEN || next.Embedding.Provider != view.EmbeddingProvider || next.Embedding.Model != view.EmbeddingModel || next.Embedding.BaseURL != view.EmbeddingBaseURL || next.Embedding.BatchSize != 24 || next.Embedding.CustomExtensions != ".go,.ts" || next.Embedding.MCPPackage != "@example/context-mcp" {
		t.Fatalf("language or embedding settings = %+v", settingsView(next))
	}
}

func TestBoundSetLanguagePersistsAndRejectsUnsupportedLanguage(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	if result := service.SetLanguage("zh-CN"); !result.OK || core.Settings().Language != config.LanguageZH {
		t.Fatalf("set language = %+v, saved %q", result, core.Settings().Language)
	}
	if result := service.SetLanguage("fr"); result.OK || core.Settings().Language != config.LanguageZH {
		t.Fatalf("unsupported language changed config: %+v", result)
	}
}

func TestBoundSaveSettingsValidatesAndRollsBackAutostartFailure(t *testing.T) {
	service, core, _, autostart, _ := fakeClientService()
	previous := core.Settings()
	invalid := settingsView(previous)
	invalid.EmbeddingPort = invalid.MilvusPort
	if result := service.SaveSettings(invalid); result.OK || len(core.updates) != 0 {
		t.Fatal("invalid settings reached core")
	}
	invalid = settingsView(previous)
	invalid.ManualLANAddresses = []string{"invalid"}
	if result := service.SaveSettings(invalid); result.OK || len(core.updates) != 0 {
		t.Fatal("invalid address reached core")
	}
	view := settingsView(previous)
	view.Autostart, view.MilvusPort = true, 19531
	autostart.setErr = errors.New("fake registry denied")
	if result := service.SaveSettings(view); result.OK || !strings.Contains(result.Error, "fake registry denied") {
		t.Fatalf("save = %+v", result)
	}
	if !reflect.DeepEqual(core.Settings(), previous) || len(core.updates) != 2 {
		t.Fatal("autostart failure did not restore previous core settings")
	}
}

func TestBoundSaveSettingsDisableAutostartAndCoreError(t *testing.T) {
	service, core, _, autostart, _ := fakeClientService()
	autostart.command = "fake-command"
	if result := service.SaveSettings(settingsView(core.Settings())); !result.OK || !autostart.disabled {
		t.Fatalf("disable autostart = %+v", result)
	}
	core.updateErr = errors.New("cannot persist fake-password")
	result := service.SaveSettings(settingsView(core.Settings()))
	if result.OK || strings.Contains(result.Error, "fake-password") {
		t.Fatalf("core error = %+v", result)
	}
}

func TestBoundSaveSettingsRedactsSubmittedEmbeddingKeyOnFailure(t *testing.T) {
	for _, mode := range []string{"validation", "autostart", "core"} {
		t.Run(mode, func(t *testing.T) {
			service, core, _, autostart, _ := fakeClientService()
			var lines []string
			service.options.log = func(line string) { lines = append(lines, line) }
			previous := core.Settings()
			marker := previous
			marker.Embedding.APIKey = "local-tei"
			service.rememberSecrets(marker)
			view := settingsView(previous)
			replacement := "replacement-embedding-api-key"
			view.EmbeddingAPIKey = &replacement
			message := previous.Embedding.APIKey + " " + replacement + " local-tei"
			switch mode {
			case "validation":
				view.ManualLANAddresses = []string{message}
			case "autostart":
				autostart.getErr = errors.New(message)
			case "core":
				core.updateErr = errors.New(message)
			}
			result := service.SaveSettings(view)
			if result.OK || result.Error == "" || core.Settings().Embedding.APIKey != previous.Embedding.APIKey {
				t.Fatalf("failed settings changed credential or succeeded: %+v", result)
			}
			service.note(message)
			for _, output := range []string{result.Error, strings.Join(lines, "\n")} {
				if strings.Contains(output, previous.Embedding.APIKey) || strings.Contains(output, replacement) {
					t.Fatal("settings failure exposed an old or submitted embedding API key")
				}
				if mode != "validation" && (!strings.Contains(output, "local-tei") || !strings.Contains(output, "[redacted]")) {
					t.Fatal("settings failure redacted the public embedding marker")
				}
			}
		})
	}
}

func TestClientRedactionPreservesLocalTEIAndHidesCustomEmbeddingKey(t *testing.T) {
	for _, apiKey := range []string{"", "local-tei", "custom-embedding-api-key"} {
		settings := config.DefaultClient()
		settings.Embedding.APIKey = apiKey
		message := "local-tei custom-embedding-api-key"
		got := redact(message, settings)
		if !strings.Contains(got, "local-tei") || apiKey == "custom-embedding-api-key" && strings.Contains(got, apiKey) {
			t.Fatal("client view redaction changed public marker or leaked custom API key")
		}
	}
}

func TestBoundImportPairingUsesNativePickerAndCore(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	core.status.Paired, core.status.Running = false, false
	result := service.ImportPairing()
	if !result.OK || string(core.imported) != "fake-pairing-file" || core.starts != 1 || !core.Status().Paired {
		t.Fatalf("import = %+v", result)
	}
	service.options.pickPairing = func() ([]byte, error) { return nil, nil }
	if result := service.ImportPairing(); !result.Cancelled || result.OK {
		t.Fatalf("cancel = %+v", result)
	}
	service.options.pickPairing = func() ([]byte, error) { return nil, errors.New("fake dialog denied") }
	if result := service.ImportPairing(); result.OK || !strings.Contains(result.Error, "fake dialog denied") {
		t.Fatalf("dialog failure = %+v", result)
	}
	service.options.pickPairing = func() ([]byte, error) { return []byte("bad-pair"), nil }
	core.importErr = errors.New("invalid fake pair")
	if result := service.ImportPairing(); result.OK || result.Error == "" {
		t.Fatalf("invalid pair = %+v", result)
	}
}

func TestBoundRegisterMCPUsesCurrentFakeCoreSettings(t *testing.T) {
	service, core, mcp, _, _ := fakeClientService()
	core.settings.Listeners["milvus"] = config.Listener{Port: 19531, Enabled: true}
	result := service.RegisterMCP(context.Background())
	if !result.OK || mcp.registered == nil || mcp.registered.Listeners["milvus"].Port != 19531 || mcp.registered.Milvus.Password != "fake-password" || result.MCP.State != mcpreg.Registered || result.MCP.Connected || result.MCP.LastCheckedAt != nil {
		t.Fatalf("register = %+v", result)
	}
	assertNoSecrets(t, result, core.settings)
	core.status.Paired = false
	mcp.registered = nil
	if result := service.RegisterMCP(context.Background()); result.OK || mcp.registered != nil {
		t.Fatal("unpaired client registered MCP")
	}
}

func TestBoundRemoveMCPUsesFakeAndReturnsStatus(t *testing.T) {
	service, core, mcp, _, _ := fakeClientService()
	result := service.RemoveMCP(context.Background())
	if !result.OK || !mcp.removed || result.MCP.State != mcpreg.Missing {
		t.Fatalf("remove = %+v", result)
	}
	mcp.removeErr = errors.New("fake-password fake failure")
	result = service.RemoveMCP(context.Background())
	if result.OK || result.Error == "" {
		t.Fatalf("failure = %+v", result)
	}
	assertNoSecrets(t, result, core.settings)
}

func TestBoundLogsReturnLast200LinesAndRedactSecrets(t *testing.T) {
	service, core, _, _, _ := fakeClientService()
	service.options.readLogs = func() ([]string, error) {
		lines := make([]string, 220)
		for index := range lines {
			lines[index] = fmt.Sprintf("%03d fake-password fake-relay-token fake-stcp-secret fake-private-key", index)
		}
		return lines, nil
	}
	result := service.Logs()
	if len(result.Lines) != 200 || !strings.HasPrefix(result.Lines[0], "020 ") || !strings.HasPrefix(result.Lines[199], "219 ") {
		t.Fatalf("unexpected tail length or order: %d", len(result.Lines))
	}
	assertNoSecrets(t, result, core.settings)
	service.options.readLogs = func() ([]string, error) { return nil, errors.New("fake-password log denied") }
	result = service.Logs()
	if len(result.Lines) != 0 || result.Error == "" {
		t.Fatalf("logs failure = %+v", result)
	}
	assertNoSecrets(t, result, core.settings)
}

func TestBoundMethodContracts(t *testing.T) {
	typeOf := reflect.TypeFor[*ClientService]()
	want := map[string]bool{
		"Status": true, "Settings": true, "Logs": true, "ImportPairing": true,
		"SaveSettings": true, "SetLanguage": true, "RegisterMCP": true, "RemoveMCP": true, "CheckMCPConnection": true,
		"Dashboard": true, "OpenDataFolder": true, "StartIndex": true, "CancelIndex": true,
		"IndexStatus": true, "LocalCodebases": true, "Locations": true, "ListFolder": true,
		"CancelAllIndex": true, "RemoveQueued": true, "IndexLogs": true,
		"SetAutoRepairPaused": true, "CancelAutoRepair": true,
		"Update": true, "CheckUpdate": true, "RequestUpdateInstall": true,
		"OpenInstallFolder": true, "ReadyForUpdate": true, "DismissUpdatedBuild": true,
	}
	for index := range typeOf.NumMethod() {
		method := typeOf.Method(index)
		if strings.HasPrefix(method.Name, "Service") {
			continue
		}
		if !want[method.Name] || !validBindingResult(method) {
			t.Fatalf("unexpected bound method: %s", method.Name)
		}
		delete(want, method.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing bound methods: %v", want)
	}
}

func validBindingResult(method reflect.Method) bool {
	if method.Name == "Locations" || method.Name == "ListFolder" {
		return method.Type.NumOut() == 2 && method.Type.Out(0).Kind() == reflect.Struct && method.Type.Out(1) == reflect.TypeFor[error]()
	}
	if method.Name == "LocalCodebases" {
		return method.Type.NumOut() == 1 && method.Type.Out(0).Kind() == reflect.Slice && method.Type.Out(0).Elem().Kind() == reflect.Struct
	}
	return method.Type.NumOut() == 1 && method.Type.Out(0).Kind() == reflect.Struct
}

func assertNoSecrets(t *testing.T, response any, settings config.Client) {
	t.Helper()
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{settings.ClientKeyPEM, settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password} {
		if secret != "" && strings.Contains(string(data), secret) {
			t.Fatal("plaintext secret in bound response")
		}
	}
}

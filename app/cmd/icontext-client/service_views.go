package main

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/applog"
	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/mcpreg"
	"icontext/internal/pathsel"
)

type PathView struct {
	State     string `json:"state"`
	Address   string `json:"address"`
	LastError string `json:"last_error"`
}

type ListenerView struct {
	Target    string `json:"target"`
	Address   string `json:"address"`
	Enabled   bool   `json:"enabled"`
	Listening bool   `json:"listening"`
	LastError string `json:"last_error"`
}

type StatusResponse struct {
	Paired       bool            `json:"paired"`
	Running      bool            `json:"running"`
	Connecting   bool            `json:"connecting"`
	ServerID     string          `json:"server_id"`
	Path         string          `json:"path"`
	RTTMS        float64         `json:"rtt_ms"`
	RTTSamplesMS []float64       `json:"rtt_samples_ms"`
	Version      string          `json:"version"`
	BuildID      string          `json:"build_id"`
	Update       UpdateStatus    `json:"update"`
	LAN          PathView        `json:"lan"`
	Relay        PathView        `json:"relay"`
	Listeners    []ListenerView  `json:"listeners"`
	MCP          mcpreg.Status   `json:"mcp"`
	Migration    MigrationStatus `json:"migration"`
	Tray         string          `json:"tray"`
	LastError    string          `json:"last_error"`
}

type SettingsView struct {
	Language           config.Language `json:"language"`
	EmbeddingProvider  string          `json:"embedding_provider"`
	EmbeddingModel     string          `json:"embedding_model"`
	EmbeddingBaseURL   string          `json:"embedding_base_url"`
	HasEmbeddingAPIKey bool            `json:"has_embedding_api_key"`
	EmbeddingAPIKey    *string         `json:"embedding_api_key"`
	EmbeddingBatchSize int             `json:"embedding_batch_size"`
	CustomExtensions   string          `json:"custom_extensions"`
	MCPPackage         string          `json:"mcp_package"`
	AutoRepairEnabled  bool            `json:"auto_repair_enabled"`
	AutoUpdate         bool            `json:"auto_update"`
	ManualLANAddresses []string        `json:"manual_lan_addresses"`
	MilvusPort         int             `json:"milvus_port"`
	EmbeddingPort      int             `json:"embedding_port"`
	GrafanaPort        int             `json:"grafana_port"`
	GrafanaEnabled     bool            `json:"grafana_enabled"`
	RelayEnabled       bool            `json:"relay_enabled"`
	Autostart          bool            `json:"autostart"`
}

type SettingsResponse struct {
	Settings SettingsView `json:"settings"`
	Error    string       `json:"error"`
}

type LogsResponse struct {
	Lines []string `json:"lines"`
	Error string   `json:"error"`
}

func (service *ClientService) Status() StatusResponse {
	service.requestMigrationRefresh(false)
	core := service.options.core.Status()
	settings := service.options.core.Settings()
	service.mu.Lock()
	status := StatusResponse{MCP: service.mcp, Migration: service.migration, LastError: service.lastError}
	status.Update = service.updateStatus
	status.Migration.Conflicts = append([]PortConflict{}, service.migration.Conflicts...)
	service.mu.Unlock()
	status.Update = service.Update()
	status.Paired, status.Running, status.ServerID = core.Paired, core.Running, core.ServerID
	status.Connecting = isConnecting(core)
	status.Path, status.RTTMS = core.Connection.Path, float64(core.Connection.RTT)/float64(time.Millisecond)
	status.RTTSamplesMS = append([]float64{}, core.RTTSamplesMS...)
	status.Version = appinfo.DisplayVersion()
	status.BuildID = appinfo.BuildID
	status.LAN, status.Relay = pathViews(core, settings)
	status.Listeners = listenerViews(core, status.Migration, settings)
	status.Tray = deriveTrayState(status.Path, status.Connecting)
	if status.LastError == "" && core.Paired {
		status.LastError = core.LastError
	}
	if status.LastError == "" && core.Connection.Path == pathsel.PathOffline {
		status.LastError = core.Connection.LastError
	}
	return redactStatus(status, settings)
}

type traySnapshot struct {
	path       string
	connecting bool
	tray       string
}

func isConnecting(core clientapp.Status) bool {
	return core.Paired && core.Running && (core.Connecting || (core.Connection.Path == pathsel.PathOffline && core.Connection.LastError == ""))
}

func deriveTrayState(path string, connecting bool) string {
	if path == pathsel.PathLAN || path == pathsel.PathRelay {
		return "ok"
	}
	if connecting {
		return "degraded"
	}
	return "offline"
}

func (service *ClientService) trayStatus() traySnapshot {
	core := service.options.core.Status()
	path := core.Connection.Path
	connecting := isConnecting(core)
	return traySnapshot{path: path, connecting: connecting, tray: deriveTrayState(path, connecting)}
}

func pathViews(core clientapp.Status, settings config.Client) (PathView, PathView) {
	lan := PathView{State: "missing", Address: core.LAN.Address, LastError: core.LAN.LastError}
	if lan.Address != "" {
		lan.State = "found"
	}
	if core.Connection.Path == pathsel.PathLAN {
		lan.State, lan.Address, lan.LastError = "connected", core.Connection.Address, ""
	}
	relay := PathView{State: "disconnected", Address: core.RelayPath.Address, LastError: core.Relay.LastError}
	if relay.LastError == "" {
		relay.LastError = core.RelayPath.LastError
	}
	if core.Relay.Running && core.Relay.LoggedIn {
		relay.State = "ready"
	}
	if !settings.Relay.Enabled {
		relay.State, relay.LastError = "disabled", ""
	}
	return lan, relay
}

func listenerViews(core clientapp.Status, migration MigrationStatus, settings config.Client) []ListenerView {
	names := []string{"milvus", "embed"}
	for name, listener := range settings.Listeners {
		if name != "milvus" && name != "embed" && listener.Enabled {
			names = append(names, name)
		}
	}
	sort.Strings(names[2:])
	views := make([]ListenerView, 0, len(names))
	for _, name := range names {
		listener := core.Listeners[name]
		configured := settings.Listeners[name]
		view := ListenerView{Target: name, Address: net.JoinHostPort("127.0.0.1", strconv.Itoa(configured.Port)), Enabled: configured.Enabled, Listening: listener.Listening, LastError: listener.LastError}
		view.LastError = listenerError(view, configured.Port, migration)
		views = append(views, view)
	}
	return views
}

func listenerError(listener ListenerView, port int, migration MigrationStatus) string {
	if listener.Listening || !listener.Enabled || listener.LastError != "" {
		return listener.LastError
	}
	for _, conflict := range migration.Conflicts {
		if conflict.Target == listener.Target && conflict.Port == port {
			return fmt.Sprintf("local TCP port %d is used by process %d", conflict.Port, conflict.PID)
		}
	}
	return ""
}

func (service *ClientService) Settings() SettingsResponse {
	service.requestMigrationRefresh(false)
	settings := service.options.core.Settings()
	view := settingsView(settings)
	command, err := service.options.autostart.Get()
	if err != nil {
		return SettingsResponse{Settings: view, Error: redact(err.Error(), settings)}
	}
	view.Autostart = command != ""
	return SettingsResponse{Settings: view}
}

func settingsView(settings config.Client) SettingsView {
	return SettingsView{
		Language: settings.Language, EmbeddingProvider: settings.Embedding.Provider, EmbeddingModel: settings.Embedding.Model, EmbeddingBaseURL: settings.Embedding.BaseURL, HasEmbeddingAPIKey: settings.Embedding.APIKey != "", EmbeddingBatchSize: settings.Embedding.BatchSize, CustomExtensions: settings.Embedding.CustomExtensions, MCPPackage: settings.Embedding.MCPPackage,
		AutoRepairEnabled:  settings.AutoRepairEnabled,
		AutoUpdate:         settings.AutoUpdate,
		ManualLANAddresses: append([]string{}, settings.ManualLANAddresses...),
		MilvusPort:         settings.Listeners["milvus"].Port, EmbeddingPort: settings.Listeners["embed"].Port,
		GrafanaPort: settings.Listeners["grafana"].Port, GrafanaEnabled: settings.Listeners["grafana"].Enabled,
		RelayEnabled: settings.Relay.Enabled, Autostart: settings.Autostart,
	}
}

func (service *ClientService) Logs() LogsResponse {
	lines, err := service.options.readLogs()
	return service.logsResponse(lines, err)
}

func (service *ClientService) IndexLogs() LogsResponse {
	if service.options.readIndexLogs == nil {
		return LogsResponse{Lines: []string{}}
	}
	lines, err := service.options.readIndexLogs()
	return service.logsResponse(lines, err)
}

func (service *ClientService) logsResponse(lines []string, err error) LogsResponse {
	settings := service.options.core.Settings()
	service.rememberSecrets(settings)
	if err != nil {
		return LogsResponse{Lines: []string{}, Error: service.events.Redact(err.Error())}
	}
	if len(lines) > 200 {
		lines = lines[len(lines)-200:]
	}
	safe := make([]string, 0, len(lines))
	for _, line := range lines {
		safe = append(safe, service.events.Redact(line))
	}
	return LogsResponse{Lines: safe}
}

func redact(text string, settings config.Client) string {
	var redactor applog.Redactor
	redactor.Remember(settings.ClientKeyPEM, settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password)
	if apiKey := settings.Embedding.APIKey; apiKey != "" && apiKey != "local-tei" {
		redactor.Remember(apiKey)
	}
	return redactor.Redact(text)
}

func redactStatus(status StatusResponse, settings config.Client) StatusResponse {
	status.LastError = redact(status.LastError, settings)
	status.LAN.LastError = redact(status.LAN.LastError, settings)
	status.Relay.LastError = redact(status.Relay.LastError, settings)
	status.MCP.LastError = redact(status.MCP.LastError, settings)
	status.Migration.LastError = redact(status.Migration.LastError, settings)
	for index := range status.Listeners {
		status.Listeners[index].LastError = redact(status.Listeners[index].LastError, settings)
	}
	return status
}

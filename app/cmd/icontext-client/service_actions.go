package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/indexer"
	"icontext/internal/mcpreg"
)

type ActionResult struct {
	OK         bool                `json:"ok"`
	Cancelled  bool                `json:"cancelled"`
	Error      string              `json:"error"`
	PathErrors []indexer.PathError `json:"path_errors,omitempty"`
}

type MCPResult struct {
	OK    bool          `json:"ok"`
	MCP   mcpreg.Status `json:"mcp"`
	Error string        `json:"error"`
}

func (service *ClientService) OpenDataFolder() ActionResult {
	return service.actionResult(service.options.openData())
}

func (service *ClientService) ImportPairing() ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	data, err := service.options.pickPairing()
	if err != nil {
		return service.actionResult(err)
	}
	if len(data) == 0 {
		return ActionResult{Cancelled: true}
	}
	if err := service.options.core.ImportPairing(data); err != nil {
		return service.actionResult(service.handleBindError(err))
	}
	err = service.ensureStarted()
	service.syncUpdateRepairHold()
	service.checkAutoRepair(service.ctx)
	err = service.refreshMigrationAfterAction(err)
	service.refreshMCP(service.ctx)
	return service.actionResult(err)
}

func (service *ClientService) SaveSettings(view SettingsView) ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	previous := service.options.core.Settings()
	next := applySettingsView(previous, view)
	service.rememberSecrets(next)
	if err := config.ValidateClient(next); err != nil {
		return service.actionResult(err)
	}
	command, err := service.options.autostart.Get()
	if err != nil {
		return service.actionResult(err)
	}
	if err := service.options.core.UpdateSettings(next); err != nil {
		return service.actionResult(service.handleBindError(err))
	}
	if err := service.setAutostart(next.Autostart, command != ""); err != nil {
		rollbackErr := service.handleBindError(service.options.core.UpdateSettings(previous))
		return service.actionResult(errors.Join(err, rollbackErr))
	}
	err = service.ensureStarted()
	service.syncUpdateRepairHold()
	service.checkAutoRepair(service.ctx)
	err = service.refreshMigrationAfterAction(err)
	service.refreshMCP(service.ctx)
	return service.actionResult(err)
}

func (service *ClientService) handleBindError(err error) error {
	var bindErr *clientapp.ListenerBindError
	if errors.As(err, &bindErr) {
		return service.diagnoseBindFailure(service.ctx, err, bindErr)
	}
	return err
}

func (service *ClientService) refreshMigrationAfterAction(err error) error {
	var bindErr *clientapp.ListenerBindError
	if errors.As(err, &bindErr) {
		return service.diagnoseBindFailure(service.ctx, err, bindErr)
	}
	service.refreshMigration(service.ctx)
	return err
}

func applySettingsView(settings config.Client, view SettingsView) config.Client {
	settings = config.CloneClient(settings)
	settings.ManualLANAddresses = []string{}
	for _, address := range view.ManualLANAddresses {
		if address = strings.TrimSpace(address); address != "" {
			settings.ManualLANAddresses = append(settings.ManualLANAddresses, address)
		}
	}
	setListenerPort(&settings, "milvus", view.MilvusPort)
	setListenerPort(&settings, "embed", view.EmbeddingPort)
	settings.Listeners["grafana"] = config.Listener{Port: view.GrafanaPort, Enabled: view.GrafanaEnabled}
	settings.Relay.Enabled, settings.Autostart = view.RelayEnabled, view.Autostart
	settings.AutoRepairEnabled = view.AutoRepairEnabled
	settings.AutoUpdate = view.AutoUpdate
	settings.Language = view.Language
	settings.Embedding.Provider, settings.Embedding.Model = strings.TrimSpace(view.EmbeddingProvider), strings.TrimSpace(view.EmbeddingModel)
	settings.Embedding.BaseURL = strings.TrimSpace(view.EmbeddingBaseURL)
	settings.Embedding.BatchSize, settings.Embedding.CustomExtensions, settings.Embedding.MCPPackage = view.EmbeddingBatchSize, strings.TrimSpace(view.CustomExtensions), strings.TrimSpace(view.MCPPackage)
	if view.EmbeddingAPIKey != nil && *view.EmbeddingAPIKey != "" {
		settings.Embedding.APIKey = *view.EmbeddingAPIKey
	}
	return settings
}

func (service *ClientService) SetLanguage(language string) ActionResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	settings := config.CloneClient(service.options.core.Settings())
	settings.Language = config.Language(language)
	if err := config.ValidateLanguage(settings.Language); err != nil {
		return service.actionResult(err)
	}
	return service.actionResult(service.options.core.UpdateSettings(settings))
}

func setListenerPort(settings *config.Client, target string, port int) {
	listener := settings.Listeners[target]
	listener.Port = port
	settings.Listeners[target] = listener
}

func (service *ClientService) setAutostart(enabled, wasEnabled bool) error {
	if enabled == wasEnabled {
		return nil
	}
	if enabled {
		return service.options.autostart.Enable(service.options.executable)
	}
	return service.options.autostart.Disable()
}

func (service *ClientService) RegisterMCP(ctx context.Context) MCPResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	service.mcpActions.Lock()
	defer service.mcpActions.Unlock()
	if err := service.mcpJobGuard(); err != nil {
		return service.mcpResult("register", err)
	}
	if !service.options.core.Status().Paired {
		return service.mcpResult("register", errors.New("client: import a pairing file before registering MCP"))
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	err := service.options.mcp.Register(ctx, service.options.core.Settings())
	service.registrationChanged()
	if err == nil {
		service.note("Claude Code MCP registration updated")
	}
	return service.mcpResult("register", err)
}

func (service *ClientService) RemoveMCP(ctx context.Context) MCPResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	service.mcpActions.Lock()
	defer service.mcpActions.Unlock()
	if err := service.mcpJobGuard(); err != nil {
		return service.mcpResult("remove", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err := service.options.mcp.Remove(ctx)
	service.registrationChanged()
	if err == nil {
		service.note("Claude Code MCP registration removed")
	}
	return service.mcpResult("remove", err)
}

func (service *ClientService) CheckMCPConnection(ctx context.Context) MCPResult {
	service.actions.Lock()
	defer service.actions.Unlock()
	service.mcpActions.Lock()
	defer service.mcpActions.Unlock()
	if err := service.mcpJobGuard(); err != nil {
		return service.mcpResult("check", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	connection := service.options.mcp.CheckConnection(ctx)
	service.checkMCP()
	now := time.Now()
	service.mu.Lock()
	service.mcp.ConnectionState, service.mcp.LastError = connection.State, connection.LastError
	service.mcp.Connected = connection.Connected && service.mcp.State == mcpreg.Registered
	service.mcp.LastCheckedAt = &now
	service.mu.Unlock()
	if !connection.Connected {
		return service.mcpResult("check", errors.New("\u8fde\u63a5\u68c0\u6d4b\u672a\u901a\u8fc7\uff0c\u8bf7\u68c0\u67e5 Claude Code MCP \u914d\u7f6e\u548c\u672c\u5730\u7aef\u53e3\u3002"))
	}
	return service.mcpResult("check", nil)
}

func (service *ClientService) mcpJobGuard() error {
	if service.updateInstalling() {
		return errors.New("update: client is restarting to install an update")
	}
	if service.options.indexer == nil {
		return nil
	}
	status := service.options.indexer.Status()
	if status.State == indexer.Starting || status.State == indexer.Indexing || len(status.Queue) > 0 {
		return errors.New("\u7d22\u5f15\u4efb\u52a1\u6b63\u5728\u8fd0\u884c\u6216\u6392\u961f\uff0c\u8bf7\u5b8c\u6210\u6216\u53d6\u6d88\u540e\u518d\u68c0\u6d4b\u8fde\u63a5\u6216\u66f4\u6539 MCP \u6ce8\u518c\u3002")
	}
	return nil
}

func (service *ClientService) registrationChanged() {
	service.mu.Lock()
	service.mcp.Connected, service.mcp.ConnectionState, service.mcp.LastError = false, "", ""
	service.mu.Unlock()
	service.checkMCP()
}

func (service *ClientService) mcpResult(operation string, err error) MCPResult {
	service.mu.Lock()
	status := service.mcp
	service.mu.Unlock()
	result := MCPResult{OK: err == nil, MCP: status}
	settings := service.options.core.Settings()
	result.MCP.LastError = redact(result.MCP.LastError, settings)
	if err != nil {
		result.Error = redact(err.Error(), settings)
		service.note("MCP " + operation + " failed: " + err.Error())
	}
	return result
}

func (service *ClientService) actionResult(err error) ActionResult {
	if err != nil {
		service.note("client action failed: " + err.Error())
		return ActionResult{Error: service.events.Redact(err.Error())}
	}
	return ActionResult{OK: true}
}

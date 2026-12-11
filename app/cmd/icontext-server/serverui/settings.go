package serverui

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"unicode"

	"icontext/internal/config"
)

func (service *Service) Settings() SettingsView {
	settings := service.core.Settings()
	service.rememberSecrets(settings)
	enabled, err := service.desktop.AutostartEnabled()
	view := settingsView(settings)
	if err != nil {
		view.AutostartError = service.redact(err.Error())
		return view
	}
	view.Autostart = enabled
	return view
}

func settingsView(settings config.Server) SettingsView {
	return SettingsView{
		Language: settings.Language, EmbeddingProvider: settings.Embedding.Provider, EmbeddingModel: settings.Embedding.Model, EmbeddingBaseURL: settings.Embedding.BaseURL, HasEmbeddingAPIKey: settings.Embedding.APIKey != "", EmbeddingBatchSize: settings.Embedding.BatchSize, CustomExtensions: settings.Embedding.CustomExtensions, MCPPackage: settings.Embedding.MCPPackage,
		GatewayPort: settings.GatewayPort, LANEnabled: settings.LANEnabled, DiscoveryPort: settings.DiscoveryPort,
		RelayAddr: settings.Relay.Addr, RelayPort: settings.Relay.Port, RelayEnabled: settings.Relay.Enabled,
		HasRelayToken: settings.Relay.Token != "", HasRelaySecret: settings.Relay.SecretKey != "",
		MilvusUser: settings.Milvus.User, HasPassword: settings.Milvus.Password != "", Autostart: settings.Autostart,
	}
}

func (service *Service) SaveSettings(update SettingsUpdate) Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	next := mergeSettings(service.core.Settings(), update)
	service.rememberSecrets(next)
	if fields := validateSettings(next); len(fields) != 0 {
		return Result{Code: "validation", Fields: fields}
	}
	previousAutostart, err := service.desktop.AutostartEnabled()
	if err != nil {
		return service.failure("autostart", err)
	}
	changed := previousAutostart != next.Autostart
	if changed {
		if err := service.desktop.SetAutostart(next.Autostart); err != nil {
			return service.failure("autostart", err)
		}
	}
	if err := service.core.UpdateSettings(next); err != nil {
		return service.settingsFailure(err, changed, previousAutostart)
	}
	if err := service.ensureStarted(); err != nil {
		return service.failure("gateway_start", err)
	}
	return Result{OK: true}
}

func (service *Service) SetLanguage(language string) Result {
	service.actionsMu.Lock()
	defer service.actionsMu.Unlock()
	next := config.CloneServer(service.core.Settings())
	next.Language = config.Language(language)
	if err := config.ValidateLanguage(next.Language); err != nil {
		return Result{Code: "validation", Fields: map[string]string{"language": "language"}}
	}
	if err := service.core.UpdateSettings(next); err != nil {
		return service.failure("save_settings", err)
	}
	return Result{OK: true}
}

func (service *Service) settingsFailure(err error, changed, previousAutostart bool) Result {
	if changed {
		err = errors.Join(err, service.desktop.SetAutostart(previousAutostart))
	}
	return service.failure("save_settings", err)
}

func mergeSettings(settings config.Server, update SettingsUpdate) config.Server {
	settings = config.CloneServer(settings)
	settings.Language = update.Language
	settings.GatewayPort, settings.LANEnabled, settings.DiscoveryPort = update.GatewayPort, update.LANEnabled, update.DiscoveryPort
	settings.Relay.Addr, settings.Relay.Port, settings.Relay.Enabled = strings.TrimSpace(update.RelayAddr), update.RelayPort, update.RelayEnabled
	settings.Milvus.User, settings.Autostart = strings.TrimSpace(update.MilvusUser), update.Autostart
	settings.Embedding.Provider, settings.Embedding.Model = strings.TrimSpace(update.EmbeddingProvider), strings.TrimSpace(update.EmbeddingModel)
	settings.Embedding.BaseURL = strings.TrimSpace(update.EmbeddingBaseURL)
	settings.Embedding.BatchSize, settings.Embedding.CustomExtensions, settings.Embedding.MCPPackage = update.EmbeddingBatchSize, strings.TrimSpace(update.CustomExtensions), strings.TrimSpace(update.MCPPackage)
	if update.RelayToken != nil {
		settings.Relay.Token = *update.RelayToken
	}
	if update.RelaySecret != nil {
		settings.Relay.SecretKey = *update.RelaySecret
	}
	if update.Password != nil {
		settings.Milvus.Password = *update.Password
	}
	if update.EmbeddingAPIKey != nil && *update.EmbeddingAPIKey != "" {
		settings.Embedding.APIKey = *update.EmbeddingAPIKey
	}
	return settings
}

func validateSettings(settings config.Server) map[string]string {
	fields := make(map[string]string)
	if err := config.ValidateLanguage(settings.Language); err != nil {
		fields["language"] = "language"
	}
	if err := config.ValidateEmbedding(settings.Embedding); err != nil {
		validateEmbeddingFields(fields, settings.Embedding)
	}
	validatePortField(fields, "gateway_port", settings.GatewayPort)
	validatePortField(fields, "discovery_port", settings.DiscoveryPort)
	if settings.Relay.Enabled || settings.Relay.Port != 0 {
		validatePortField(fields, "relay_port", settings.Relay.Port)
	}
	if settings.Relay.Enabled || settings.Relay.Addr != "" {
		address := net.JoinHostPort(settings.Relay.Addr, "1")
		if err := config.ValidateAddress("relay", address); err != nil {
			fields["relay_addr"] = "host"
		}
	}
	validateCredentials(fields, settings)
	return fields
}

func validateEmbeddingFields(fields map[string]string, embedding config.EmbeddingConfig) {
	for _, field := range []struct{ name, value string }{
		{"embedding_provider", embedding.Provider},
		{"embedding_model", embedding.Model},
		{"custom_extensions", embedding.CustomExtensions},
		{"mcp_package", embedding.MCPPackage},
	} {
		if strings.TrimSpace(field.value) == "" {
			fields[field.name] = "required"
		}
	}
	baseURL := config.DefaultEmbedding()
	baseURL.BaseURL = embedding.BaseURL
	if err := config.ValidateEmbedding(baseURL); err != nil {
		fields["embedding_base_url"] = "url"
	}
	batchSize := config.DefaultEmbedding()
	batchSize.BatchSize = embedding.BatchSize
	if err := config.ValidateEmbedding(batchSize); err != nil {
		fields["embedding_batch_size"] = "range"
	}
}

func validatePortField(fields map[string]string, name string, port int) {
	if err := config.ValidatePort(name, port); err != nil {
		fields[name] = "port"
	}
}

func validateCredentials(fields map[string]string, settings config.Server) {
	if settings.Relay.Enabled && settings.Relay.Token == "" {
		fields["relay_token"] = "required"
	}
	if settings.Relay.Enabled && settings.Relay.SecretKey == "" {
		fields["relay_secret"] = "required"
	}
	if strings.ContainsRune(settings.Milvus.User, ':') || strings.ContainsFunc(settings.Milvus.User, unicode.IsControl) {
		fields["milvus_user"] = "user"
	}
	if settings.Milvus.User == "" && settings.Milvus.Password != "" {
		fields["milvus_user"] = "required"
	}
	if settings.Milvus.User != "" && settings.Milvus.Password == "" {
		fields["milvus_password"] = "required"
	}
}

func relayAddress(settings config.Server) string {
	if settings.Relay.Addr == "" {
		return ""
	}
	return net.JoinHostPort(settings.Relay.Addr, strconv.Itoa(settings.Relay.Port))
}

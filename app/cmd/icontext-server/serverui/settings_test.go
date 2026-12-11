package serverui

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/config"
)

func TestSettingsExposeFlagsAndActualAutostartOnly(t *testing.T) {
	service, core, desktop, _ := testService(t)
	desktop.autostart = true
	view := service.Settings()
	if !view.HasRelayToken || !view.HasRelaySecret || !view.HasPassword || !view.Autostart || view.GatewayPort != core.settings.GatewayPort {
		t.Fatalf("incomplete settings view: %+v", view)
	}
	data, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"fake-token", "fake-secret", "fake-password", "fake-embedding-secret", "fake-ca-private-key", "fake-server-private-key"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("secret exposed in settings JSON")
		}
	}
	desktop.autostartReadErr = fakeError
	if service.Settings().AutostartError == "" {
		t.Fatal("autostart read failure was hidden")
	}
}

func TestSaveSettingsPreservesPrivateFieldsAndReplacesOnlyExplicitSecrets(t *testing.T) {
	service, core, desktop, _ := testService(t)
	previous := core.Settings()
	update := updateFor(previous)
	update.GatewayPort, update.DiscoveryPort = 28000, 28001
	update.LANEnabled, update.Autostart = false, true
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("save failed: %+v", result)
	}
	next := core.Settings()
	if next.Relay.Token != previous.Relay.Token || next.Relay.SecretKey != previous.Relay.SecretKey || next.Milvus.Password != previous.Milvus.Password {
		t.Fatal("omitted secrets were cleared")
	}
	if next.PKI != previous.PKI || !reflect.DeepEqual(next.Targets, previous.Targets) || next.Relay.ProxyName != previous.Relay.ProxyName {
		t.Fatal("GUI update replaced core-owned fields")
	}
	if next.GatewayPort != 28000 || next.DiscoveryPort != 28001 || next.LANEnabled || !desktop.autostart {
		t.Fatal("visible settings were not applied")
	}
	update.Language = config.LanguageEN
	update.EmbeddingProvider, update.EmbeddingModel, update.EmbeddingBaseURL = "OpenAI-compatible", "text-embedding-3-small", "https://embed.example/v1"
	update.EmbeddingBatchSize, update.CustomExtensions, update.MCPPackage = 32, ".go,.ts", "@example/context-mcp"
	apiKey := "embedding-secret"
	update.EmbeddingAPIKey = &apiKey
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("embedding settings save failed: %+v", result)
	}
	next = core.Settings()
	if next.Language != config.LanguageEN || next.Embedding.Provider != update.EmbeddingProvider || next.Embedding.Model != update.EmbeddingModel || next.Embedding.BaseURL != update.EmbeddingBaseURL || next.Embedding.APIKey != apiKey || next.Embedding.BatchSize != 32 || next.Embedding.CustomExtensions != ".go,.ts" || next.Embedding.MCPPackage != "@example/context-mcp" {
		t.Fatalf("language or embedding settings were not applied: %+v", next)
	}
	token, secret, password := "replacement-token", "replacement-secret", "replacement-password"
	update.RelayToken, update.RelaySecret, update.Password = &token, &secret, &password
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("secret change failed: %+v", result)
	}
	next = core.Settings()
	if next.Relay.Token != token || next.Relay.SecretKey != secret || next.Milvus.Password != password {
		t.Fatal("explicit secret changes were not applied")
	}
}

func TestSetLanguagePersistsAndRejectsUnsupportedLanguage(t *testing.T) {
	service, core, _, _ := testService(t)
	if result := service.SetLanguage("en"); !result.OK || core.Settings().Language != config.LanguageEN {
		t.Fatalf("set language = %+v, saved %q", result, core.Settings().Language)
	}
	if result := service.SetLanguage("fr"); result.OK || core.Settings().Language != config.LanguageEN {
		t.Fatalf("unsupported language changed config: %+v", result)
	}
}

func TestSaveSettingsReturnsAllInlineErrorsWithoutSideEffects(t *testing.T) {
	service, core, desktop, _ := testService(t)
	update := updateFor(core.Settings())
	update.GatewayPort, update.DiscoveryPort, update.RelayPort = 0, 65536, -1
	update.RelayAddr, update.MilvusUser = "bad host", "bad:user"
	empty := ""
	update.RelayToken, update.RelaySecret, update.Password = &empty, &empty, &empty
	result := service.SaveSettings(update)
	assertFailure(t, result, "validation")
	for _, name := range []string{"gateway_port", "discovery_port", "relay_addr", "relay_port", "relay_token", "relay_secret", "milvus_user", "milvus_password"} {
		if result.Fields[name] == "" {
			t.Errorf("missing inline error for %s", name)
		}
	}
	if core.updates != 0 || len(desktop.autostartChanges) != 0 {
		t.Fatal("invalid form changed core or OS settings")
	}
}

func TestSaveSettingsCanClearDisabledRelayAndMilvusCredentials(t *testing.T) {
	service, core, _, _ := testService(t)
	update := updateFor(core.Settings())
	empty := ""
	update.RelayEnabled = false
	update.RelayAddr, update.RelayPort = "", 0
	update.RelayToken, update.RelaySecret, update.Password = &empty, &empty, &empty
	update.MilvusUser = ""
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("clear failed: %+v", result)
	}
	view := service.Settings()
	if view.HasRelayToken || view.HasRelaySecret || view.HasPassword || view.MilvusUser != "" {
		t.Fatal("cleared credentials still configured")
	}
}

func TestSaveSettingsValidatesLanguageAndEmbeddingBeforeSideEffects(t *testing.T) {
	tests := []struct {
		name, field string
		change      func(*SettingsUpdate)
	}{
		{"language", "language", func(update *SettingsUpdate) { update.Language = "fr" }},
		{"provider", "embedding_provider", func(update *SettingsUpdate) { update.EmbeddingProvider = " " }},
		{"model", "embedding_model", func(update *SettingsUpdate) { update.EmbeddingModel = "" }},
		{"base URL", "embedding_base_url", func(update *SettingsUpdate) { update.EmbeddingBaseURL = "ftp://embed.example/v1" }},
		{"batch size zero", "embedding_batch_size", func(update *SettingsUpdate) { update.EmbeddingBatchSize = 0 }},
		{"batch size above limit", "embedding_batch_size", func(update *SettingsUpdate) { update.EmbeddingBatchSize = 4097 }},
		{"custom extensions", "custom_extensions", func(update *SettingsUpdate) { update.CustomExtensions = "" }},
		{"MCP package", "mcp_package", func(update *SettingsUpdate) { update.MCPPackage = " " }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, core, desktop, _ := testService(t)
			previous := core.Settings()
			update := updateFor(previous)
			update.Autostart = true
			test.change(&update)
			core.status.Running = false
			desktop.autostartReadErr = fakeError
			result := service.SaveSettings(update)
			assertFailure(t, result, "validation")
			if result.Fields[test.field] == "" {
				t.Fatalf("missing validation for %s", test.field)
			}
			if core.updates != 0 || core.starts != 0 || len(desktop.autostartChanges) != 0 || !reflect.DeepEqual(core.Settings(), previous) {
				t.Fatal("invalid settings changed core or OS state")
			}
		})
	}
}

func TestSaveSettingsReturnsAllEmbeddingFieldErrors(t *testing.T) {
	service, core, _, _ := testService(t)
	update := updateFor(core.Settings())
	update.Language = "unsupported"
	update.EmbeddingProvider, update.EmbeddingModel, update.CustomExtensions, update.MCPPackage = "", "", "", ""
	update.EmbeddingBaseURL, update.EmbeddingBatchSize = "relative/path", -1
	result := service.SaveSettings(update)
	assertFailure(t, result, "validation")
	for _, field := range []string{"language", "embedding_provider", "embedding_model", "embedding_base_url", "embedding_batch_size", "custom_extensions", "mcp_package"} {
		if result.Fields[field] == "" {
			t.Errorf("missing validation for %s", field)
		}
	}
}

func TestSaveSettingsPreservesBlankEmbeddingAPIKey(t *testing.T) {
	service, core, _, _ := testService(t)
	previous := core.Settings().Embedding.APIKey
	update := updateFor(core.Settings())
	blank := ""
	update.EmbeddingAPIKey = &blank
	if result := service.SaveSettings(update); !result.OK {
		t.Fatalf("save failed: %+v", result)
	}
	if core.Settings().Embedding.APIKey != previous {
		t.Fatal("blank API key replaced the saved credential")
	}
}

func TestSaveSettingsRedactsReplacementEmbeddingKeyAndPreservesLocalTEI(t *testing.T) {
	service, core, _, output := testService(t)
	settings := core.Settings()
	settings.Embedding.APIKey = "local-tei"
	service.rememberSecrets(settings)
	update := updateFor(core.Settings())
	replacement := "replacement-embedding-api-key"
	update.EmbeddingAPIKey = &replacement
	core.updateErr = errors.New("cannot save " + core.Settings().Embedding.APIKey + " " + replacement + " local-tei")
	result := service.SaveSettings(update)
	assertFailure(t, result, "save_settings")
	for _, message := range []string{result.Error, output.String()} {
		if strings.Contains(message, replacement) || strings.Contains(message, core.Settings().Embedding.APIKey) || !strings.Contains(message, "local-tei") || !strings.Contains(message, "[redacted]") {
			t.Fatal("embedding API key redaction changed public marker or leaked a credential")
		}
	}
}

func TestSaveSettingsRejectsControlCharactersInMilvusUser(t *testing.T) {
	for _, user := range []string{"bad\tuser", "bad\x7fuser", "bad\x00user"} {
		service, core, _, _ := testService(t)
		update := updateFor(core.Settings())
		update.MilvusUser = user
		result := service.SaveSettings(update)
		if result.OK || result.Fields["milvus_user"] != "user" || core.updates != 0 {
			t.Fatal("Milvus user control character reached core")
		}
	}
}

func TestSaveSettingsFailureRestoresAutostartAndRedactsOldAndNewSecrets(t *testing.T) {
	service, core, desktop, output := testService(t)
	update := updateFor(core.Settings())
	newToken := "replacement-token"
	update.RelayToken, update.Autostart = &newToken, true
	core.updateErr = errors.New("cannot save fake-token " + newToken)
	result := service.SaveSettings(update)
	assertFailure(t, result, "save_settings")
	if desktop.autostart || !reflect.DeepEqual(desktop.autostartChanges, []bool{true, false}) {
		t.Fatal("failed core update left autostart changed")
	}
	if strings.Contains(result.Error+output.String(), "fake-token") || strings.Contains(result.Error+output.String(), newToken) {
		t.Fatal("save failure leaked an old or replacement secret")
	}
}

func TestSaveSettingsAutostartFailuresDoNotReachCore(t *testing.T) {
	for _, mode := range []string{"read", "write"} {
		t.Run(mode, func(t *testing.T) {
			service, core, desktop, _ := testService(t)
			update := updateFor(core.Settings())
			update.Autostart = true
			if mode == "read" {
				desktop.autostartReadErr = fakeError
			} else {
				desktop.autostartSetErr = fakeError
			}
			assertFailure(t, service.SaveSettings(update), "autostart")
			if core.updates != 0 {
				t.Fatal("core changed after autostart failure")
			}
		})
	}
}

func TestSaveSettingsRestartsOfflineGatewayAndSurfacesStartFailure(t *testing.T) {
	service, core, _, _ := testService(t)
	core.status.Running = false
	if result := service.SaveSettings(updateFor(core.Settings())); !result.OK || core.starts != 1 {
		t.Fatalf("offline gateway did not start: %+v", result)
	}
	core.status.Running, core.startErr = false, fakeError
	assertFailure(t, service.SaveSettings(updateFor(core.Settings())), "gateway_start")
	if service.Status().State != "offline" || service.Status().Error == "" {
		t.Fatal("gateway start failure missing from status")
	}
}

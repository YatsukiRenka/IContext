package mcpreg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"icontext/internal/config"
)

func TestReadOnlyRegistrationCheck(t *testing.T) {
	settings := config.DefaultClient()
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-secret"}
	tests := []struct {
		name       string
		change     func(*serverRegistration)
		state      string
		registered bool
	}{
		{"registered", func(*serverRegistration) {}, Registered, true},
		{"stdio type", func(server *serverRegistration) { server.Type = "stdio" }, Registered, true},
		{"stale Milvus port", func(server *serverRegistration) { server.Env["MILVUS_ADDRESS"] = "127.0.0.1:19531" }, Stale, true},
		{"stale embedding port", func(server *serverRegistration) { server.Env["OPENAI_BASE_URL"] = "http://127.0.0.1:18081/v1" }, Stale, true},
		{"stale package", func(server *serverRegistration) {
			server.Args[len(server.Args)-1] = "@zilliz/claude-context-mcp@0.1.15"
		}, Stale, true},
		{"stale command", func(server *serverRegistration) { server.Command = "npx" }, Stale, true},
		{"stale arguments", func(server *serverRegistration) { server.Args = append(server.Args, "unexpected") }, Stale, true},
		{"stale credentials", func(server *serverRegistration) { server.Env["MILVUS_TOKEN"] = "fake-user:fake-old-secret" }, Stale, true},
		{"missing environment", func(server *serverRegistration) { delete(server.Env, "CUSTOM_EXTENSIONS") }, Stale, true},
		{"wrong transport", func(server *serverRegistration) { server.Type = "http" }, Stale, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := expectedRegistration(t, settings)
			test.change(&server)
			data, err := json.Marshal(map[string]any{"mcpServers": map[string]any{Name: server}})
			if err != nil {
				t.Fatal(err)
			}
			assertReadOnlyCheck(t, settings, data, test.state, test.registered)
		})
	}
}

func TestReadOnlyMissingAndMalformedConfig(t *testing.T) {
	for _, test := range []struct {
		name, data, state string
	}{
		{"no MCP servers", `{}`, Missing},
		{"empty servers", `{"mcpServers":{}}`, Missing},
		{"other server", `{"mcpServers":{"other":{"command":"fake"}}}`, Missing},
		{"project entry is not user scoped", `{"projects":{"D:\\Work":{"mcpServers":{"claude-context":{}}}}}`, Missing},
		{"malformed", `{"mcpServers":`, Unknown},
		{"non-object document", `[]`, Unknown},
		{"null document", `null`, Unknown},
		{"bad servers", `{"mcpServers":[]}`, Unknown},
		{"bad entry", `{"mcpServers":{"claude-context":42}}`, Unknown},
		{"null entry", `{"mcpServers":{"claude-context":null}}`, Unknown},
		{"bad environment", `{"mcpServers":{"claude-context":{"env":{"MILVUS_TOKEN":42}}}}`, Unknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertReadOnlyCheck(t, config.DefaultClient(), []byte(test.data), test.state, false)
		})
	}
}

func TestReadOnlyUnavailableConfigIsUnknown(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{filepath.Join(root, "missing.json"), root} {
		runner := &fakeRunner{}
		registrar := New(runner)
		registrar.configPath = path
		status := registrar.Check(config.DefaultClient())
		if status.State != Unknown || status.LastError != "" || len(runner.calls) != 0 {
			t.Fatalf("unavailable configuration started process or exposed error: %+v", status)
		}
	}
}

func TestReadOnlyDefaultConfigPathUsesUserProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	if status := New(runner).Check(config.DefaultClient()); status.State != Missing || len(runner.calls) != 0 {
		t.Fatalf("user configuration not read: %+v", status)
	}
}

func expectedRegistration(t *testing.T, settings config.Client) serverRegistration {
	t.Helper()
	variables, err := Environment(settings)
	if err != nil {
		t.Fatal(err)
	}
	server := serverRegistration{Command: "cmd", Args: []string{"/c", "npx", "-y", Package}, Env: map[string]string{}}
	for _, variable := range variables {
		key, value, _ := strings.Cut(variable, "=")
		server.Env[key] = value
	}
	return server
}

func assertReadOnlyCheck(t *testing.T, settings config.Client, data []byte, state string, registered bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".claude.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	registrar := New(runner)
	registrar.configPath = path
	status := registrar.Check(settings)
	if status.State != state || status.Registered != registered || status.Connected || status.LastCheckedAt != nil || status.LastError != "" {
		t.Fatalf("read-only status = %+v", status)
	}
	if len(runner.calls) != 0 {
		t.Fatal("read-only registration check invoked a process")
	}
	output, _ := json.Marshal(status)
	if strings.Contains(string(output), "fake-secret") || strings.Contains(string(output), "fake-old-secret") {
		t.Fatal("registration check exposed credentials")
	}
}

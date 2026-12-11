package mcpreg

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"icontext/internal/config"
)

type invocation struct {
	name string
	args []string
}

type fakeRunner struct {
	calls   []invocation
	outputs []string
	errors  []error
}

func (runner *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	index := len(runner.calls)
	runner.calls = append(runner.calls, invocation{name, append([]string(nil), args...)})
	var output string
	var err error
	if index < len(runner.outputs) {
		output = runner.outputs[index]
	}
	if index < len(runner.errors) {
		err = runner.errors[index]
	}
	return []byte(output), err
}

func TestRegisterExactArguments(t *testing.T) {
	runner := &fakeRunner{errors: []error{errors.New("not registered"), nil}}
	settings := config.DefaultClient()
	settings.Listeners["milvus"] = config.Listener{Port: 19531, Enabled: true}
	settings.Listeners["embed"] = config.Listener{Port: 18081, Enabled: true}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake password&literal%"}
	if err := New(runner).Register(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	want := []invocation{
		{"claude", []string{"mcp", "remove", "-s", "user", "claude-context"}},
		{"claude", []string{
			"mcp", "add", "-s", "user", "claude-context",
			"-e", "EMBEDDING_PROVIDER=OpenAI",
			"-e", "OPENAI_API_KEY=local-tei",
			"-e", "OPENAI_BASE_URL=http://127.0.0.1:18081/v1",
			"-e", "EMBEDDING_MODEL=papr-embed-code-1-0.6b",
			"-e", "EMBEDDING_BATCH_SIZE=64",
			"-e", "CUSTOM_EXTENSIONS=.mjs,.cjs,.mts,.cts",
			"-e", "MILVUS_ADDRESS=127.0.0.1:19531",
			"-e", "MILVUS_TOKEN=fake-user:fake password&literal%",
			"-e", "NO_PROXY=127.0.0.1,localhost",
			"-e", "no_proxy=127.0.0.1,localhost",
			"--", "cmd", "/c", "npx", "-y", "@zilliz/claude-context-mcp@0.1.16",
		}},
		{"cmd.exe", []string{"/c", "npx", "-y", "-p", "@zilliz/claude-context-mcp@0.1.16", "node", "--version"}},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("calls = %#v, want %#v", runner.calls, want)
	}
}

func TestRegisterExternalEmbeddingWithoutLocalListener(t *testing.T) {
	for _, baseURL := range []string{"http://127.0.0.1:11434/v1", "https://embed.example/custom/v1/"} {
		t.Run(baseURL, func(t *testing.T) {
			runner := &fakeRunner{}
			settings := config.DefaultClient()
			settings.Embedding.BaseURL, settings.Embedding.APIKey = baseURL, "custom-embedding-api-key"
			settings.Listeners["embed"] = config.Listener{Port: 8081, Enabled: false}
			if err := New(runner).Register(context.Background(), settings); err != nil {
				t.Fatal(err)
			}
			if len(runner.calls) != 3 || runner.calls[1].name != "claude" {
				t.Fatal("external embedding registration did not reach the runner")
			}
			args := runner.calls[1].args
			if !slices.Contains(args, "OPENAI_BASE_URL="+baseURL) || !slices.Contains(args, "OPENAI_API_KEY=custom-embedding-api-key") || slices.Contains(args, "OPENAI_API_KEY=local-tei") {
				t.Fatal("registration changed the external endpoint or custom API key")
			}
		})
	}
}

func TestCheckListSamples(t *testing.T) {
	tests := []struct {
		name, output, state string
		registered, online  bool
	}{
		{"connected", "Checking MCP server health...\r\nclaude-context: cmd /c npx -y @zilliz/claude-context-mcp@0.1.16 - \u2713 Connected\r\n", Connected, true, true},
		{"failed", "claude-context: cmd /c npx -y @zilliz/claude-context-mcp@0.1.16 - \u2717 Failed to connect\n", Failed, true, false},
		{"missing", "No MCP servers configured. Use `claude mcp add` to add a server.", Missing, false, false},
		{"other server", "other: npx tool - \u2713 Connected\nclaude-context-copy: cmd /c npx - \u2713 Connected", Missing, false, false},
		{"ansi", "\x1b[32mclaude-context: cmd /c npx tool - \u2714 Connected\x1b[0m", Connected, true, true},
		{"not connected", "claude-context: cmd /c npx tool - Not connected", Failed, true, false},
		{"disconnected", "claude-context: cmd /c npx tool - Disconnected", Failed, true, false},
		{"auth", "claude-context: cmd /c npx tool - ! Needs authentication", Failed, true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runner := &fakeRunner{outputs: []string{test.output}}
			status := New(runner).CheckConnection(context.Background())
			if status.State != test.state || status.Registered != test.registered || status.Connected != test.online {
				t.Fatalf("status = %+v", status)
			}
			if !reflect.DeepEqual(runner.calls, []invocation{{"claude", []string{"mcp", "list"}}}) {
				t.Fatalf("calls = %#v", runner.calls)
			}
		})
	}
}

func TestClaudeNotFound(t *testing.T) {
	missing := &exec.Error{Name: "claude", Err: exec.ErrNotFound}
	runner := &fakeRunner{errors: []error{missing, missing, missing}}
	registrar := New(runner)
	if status := registrar.CheckConnection(context.Background()); status.State != NotFound || !strings.Contains(status.LastError, "claude not found") {
		t.Fatalf("status = %+v", status)
	}
	if err := registrar.Register(context.Background(), config.DefaultClient()); !errors.Is(err, ErrClaudeNotFound) {
		t.Fatalf("register error = %v", err)
	}
	if err := registrar.Remove(context.Background()); !errors.Is(err, ErrClaudeNotFound) {
		t.Fatalf("remove error = %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatal("register continued after missing executable")
	}
}

func TestRemoveExactArguments(t *testing.T) {
	runner := &fakeRunner{}
	if err := New(runner).Remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(runner.calls, []invocation{{"claude", []string{"mcp", "remove", "-s", "user", "claude-context"}}}) {
		t.Fatalf("calls = %#v", runner.calls)
	}
}

func TestRegisterRejectsInvalidPortsWithoutCommands(t *testing.T) {
	for _, listener := range []config.Listener{{Port: 0, Enabled: true}, {Port: 65536, Enabled: true}, {Port: 8081}} {
		runner := &fakeRunner{}
		settings := config.DefaultClient()
		settings.Listeners["embed"] = listener
		if err := New(runner).Register(context.Background(), settings); err == nil || len(runner.calls) != 0 {
			t.Fatal("invalid listener reached runner")
		}
	}
}

func TestCommandFailureNeverReturnsCLIOutput(t *testing.T) {
	secret := "fake-secret-in-diagnostic"
	runner := &fakeRunner{outputs: []string{"", secret}, errors: []error{nil, errors.New(secret)}}
	err := New(runner).Register(context.Background(), config.DefaultClient())
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe error: %v", err)
	}
	runner = &fakeRunner{outputs: []string{secret}, errors: []error{errors.New(secret)}}
	status := New(runner).CheckConnection(context.Background())
	if status.State != Unknown || strings.Contains(status.LastError, secret) {
		t.Fatalf("unsafe status: %+v", status)
	}
}

func TestPackageWarmupFailureDoesNotUndoRegistration(t *testing.T) {
	runner := &fakeRunner{errors: []error{nil, nil, errors.New("fake npx download failed")}}
	if err := New(runner).Register(context.Background(), config.DefaultClient()); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 3 || runner.calls[2].name != "cmd.exe" {
		t.Fatal("installer package warmup missing")
	}
}

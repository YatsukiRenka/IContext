package mcpreg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"icontext/internal/config"
)

const (
	Name    = "claude-context"
	Package = "@zilliz/claude-context-mcp@0.1.16"

	Connected  = "connected"
	Failed     = "failed"
	Registered = "registered"
	Stale      = "stale"
	Missing    = "missing"
	NotFound   = "not_found"
	Unknown    = "unknown"
)

var ErrClaudeNotFound = errors.New("mcpreg: claude not found; install Claude Code and restart IContext Client")

type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Status struct {
	State           string     `json:"state"`
	Registered      bool       `json:"registered"`
	Connected       bool       `json:"connected"`
	ConnectionState string     `json:"connection_state"`
	LastCheckedAt   *time.Time `json:"last_checked_at"`
	LastError       string     `json:"last_error"`
}

type Registrar struct {
	runner     Runner
	configPath string
}

func New(runner Runner) *Registrar {
	if runner == nil {
		runner = CommandRunner{}
	}
	return &Registrar{runner: runner}
}

func (registrar *Registrar) Register(ctx context.Context, settings config.Client) error {
	args, err := registrationArgs(settings)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := registrar.Remove(ctx); errors.Is(err, ErrClaudeNotFound) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = registrar.runner.Run(ctx, "claude", args...)
	if err := commandError("register", err); err != nil {
		return err
	}
	// Match the installer warmup so the first MCP launch need not download npx's package.
	registrar.runner.Run(ctx, "cmd.exe", "/c", "npx", "-y", "-p", settings.Embedding.WithDefaults().MCPPackage, "node", "--version")
	return nil
}

func registrationArgs(settings config.Client) ([]string, error) {
	variables, err := Environment(settings)
	if err != nil {
		return nil, err
	}
	args := []string{"mcp", "add", "-s", "user", Name}
	for _, variable := range variables {
		args = append(args, "-e", variable)
	}
	return append(append(args, "--"), serverCommand(settings)...), nil
}

func serverCommand(settings config.Client) []string {
	return []string{"cmd", "/c", "npx", "-y", settings.Embedding.WithDefaults().MCPPackage}
}

// Environment contains credentials. Callers must never log it or include it in diagnostics.
func Environment(settings config.Client) ([]string, error) {
	embedding := settings.Embedding.WithDefaults()
	if err := config.ValidateEmbedding(embedding); err != nil {
		return nil, err
	}
	baseURL := strings.TrimSpace(embedding.BaseURL)
	listeners := []string{"milvus"}
	if baseURL == "" {
		listeners = append(listeners, "embed")
		baseURL = "http://127.0.0.1:" + strconv.Itoa(settings.Listeners["embed"].Port) + "/v1"
	}
	for _, name := range listeners {
		listener, ok := settings.Listeners[name]
		if !ok || !listener.Enabled {
			return nil, fmt.Errorf("mcpreg: %s listener must be enabled", name)
		}
		if err := config.ValidatePort(name, listener.Port); err != nil {
			return nil, err
		}
	}
	return []string{
		"EMBEDDING_PROVIDER=" + embedding.Provider,
		"OPENAI_API_KEY=" + embedding.APIKey,
		"OPENAI_BASE_URL=" + baseURL,
		"EMBEDDING_MODEL=" + embedding.Model,
		"EMBEDDING_BATCH_SIZE=" + strconv.Itoa(embedding.BatchSize),
		"CUSTOM_EXTENSIONS=" + embedding.CustomExtensions,
		"MILVUS_ADDRESS=127.0.0.1:" + strconv.Itoa(settings.Listeners["milvus"].Port),
		"MILVUS_TOKEN=" + settings.Milvus.User + ":" + settings.Milvus.Password,
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
	}, nil
}

func (registrar *Registrar) Remove(ctx context.Context) error {
	_, err := registrar.runner.Run(ctx, "claude", "mcp", "remove", "-s", "user", Name)
	return commandError("remove", err)
}

// CheckConnection starts registered MCP servers. Call it only for an explicit user test.
func (registrar *Registrar) CheckConnection(ctx context.Context) Status {
	output, err := registrar.runner.Run(ctx, "claude", "mcp", "list")
	if missingCommand(err) {
		return Status{State: NotFound, LastError: ErrClaudeNotFound.Error()}
	}
	status := ParseList(string(output))
	if status.Registered || err == nil {
		return status
	}
	return Status{State: Unknown, LastError: "mcpreg: cannot check claude-context; retry after checking Claude Code"}
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
var connectedWord = regexp.MustCompile(`(?i)\bconnected\b`)

func ParseList(output string) Status {
	output = ansiEscape.ReplaceAllString(output, "")
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, Name+":") {
			continue
		}
		return parseServerLine(line)
	}
	return Status{State: Missing}
}

func parseServerLine(line string) Status {
	if index := strings.LastIndex(line, " - "); index >= 0 {
		line = line[index+3:]
	} else {
		line = strings.TrimPrefix(line, Name+":")
	}
	lower := strings.ToLower(line)
	if connectedWord.MatchString(line) && !strings.Contains(lower, "not connected") && !strings.Contains(lower, "failed") {
		return Status{State: Connected, Registered: true, Connected: true}
	}
	return Status{State: Failed, Registered: true, LastError: "mcpreg: claude-context is registered but not connected"}
}

func missingCommand(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}

func commandError(action string, err error) error {
	if err == nil {
		return nil
	}
	if missingCommand(err) {
		return ErrClaudeNotFound
	}
	// CLI diagnostics can echo environment arguments containing credentials.
	return fmt.Errorf("mcpreg: %s claude-context failed; check Claude Code and retry", action)
}

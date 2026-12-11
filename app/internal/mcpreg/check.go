package mcpreg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"icontext/internal/config"
)

type serverRegistration struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// Check reads only user-scope configuration; it never invokes the CLI or a server.
func (registrar *Registrar) Check(settings config.Client) Status {
	path := registrar.configPath
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return Status{State: Unknown}
		}
		path = filepath.Join(home, ".claude.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Status{State: Unknown}
	}
	return checkRegistration(data, settings)
}

func checkRegistration(data []byte, settings config.Client) Status {
	var document map[string]json.RawMessage
	if json.Unmarshal(data, &document) != nil || document == nil {
		return Status{State: Unknown}
	}
	var servers map[string]json.RawMessage
	if raw, found := document["mcpServers"]; found && json.Unmarshal(raw, &servers) != nil {
		return Status{State: Unknown}
	}
	raw, found := servers[Name]
	if !found {
		return Status{State: Missing}
	}
	var server *serverRegistration
	if json.Unmarshal(raw, &server) != nil || server == nil {
		return Status{State: Unknown}
	}
	status := Status{State: Stale, Registered: true}
	if matchesRegistration(*server, settings) {
		status.State = Registered
	}
	return status
}

func matchesRegistration(server serverRegistration, settings config.Client) bool {
	command := serverCommand(settings)
	if server.Type != "" && server.Type != "stdio" || server.Command != command[0] || !slices.Equal(server.Args, command[1:]) {
		return false
	}
	variables, err := Environment(settings)
	if err != nil {
		return false
	}
	for _, variable := range variables {
		key, value, _ := strings.Cut(variable, "=")
		actual, found := server.Env[key]
		if !found || actual != value {
			return false
		}
	}
	return true
}

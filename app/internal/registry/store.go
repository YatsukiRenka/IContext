package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"icontext/internal/atomicfile"
)

func readClients(path string) (map[string]Client, error) {
	clients := make(map[string]Client)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return clients, nil
	}
	if err != nil {
		return nil, fmt.Errorf("registry: read %s: %w", path, err)
	}
	var entries []Client
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("registry: decode %s: %w", path, err)
	}
	if entries == nil {
		return nil, errors.New("registry: clients.json must contain a JSON array")
	}
	for _, client := range entries {
		if err := validateStoredClient(clients, client); err != nil {
			return nil, fmt.Errorf("registry: invalid clients.json entry: %w", err)
		}
		clients[client.Fingerprint] = client
	}
	return clients, nil
}

func writeClients(path string, clients map[string]Client) error {
	data, err := json.MarshalIndent(orderedClients(clients), "", "  ")
	if err != nil {
		return fmt.Errorf("registry: encode clients.json: %w", err)
	}
	if err := atomicfile.Write(path, append(data, '\n')); err != nil {
		return fmt.Errorf("registry: save clients.json: %w", err)
	}
	return nil
}

func orderedClients(clients map[string]Client) []Client {
	entries := make([]Client, 0, len(clients))
	for _, client := range clients {
		entries = append(entries, client)
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries
}

func validateStoredClient(clients map[string]Client, client Client) error {
	if err := ValidateName(client.Name); err != nil {
		return err
	}
	if err := validateFingerprint(client.Fingerprint); err != nil {
		return err
	}
	if client.Created.IsZero() {
		return errors.New("creation time is required")
	}
	return checkAvailable(clients, client.Name, client.Fingerprint)
}

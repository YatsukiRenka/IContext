package registry

import (
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"icontext/internal/appinfo"
)

var (
	ErrDuplicateName        = errors.New("registry: client name already exists")
	ErrDuplicateFingerprint = errors.New("registry: fingerprint already exists")
	ErrNotFound             = errors.New("registry: client not found")
)

type Client struct {
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	Enabled     bool      `json:"enabled"`
	Created     time.Time `json:"created"`
	LastSeen    time.Time `json:"last_seen"`
	BuildID     string    `json:"build_id,omitempty"`
}

type Registry struct {
	mu       sync.RWMutex
	path     string
	clients  map[string]Client
	onChange func(string)
}

func Open(dataDir string) (*Registry, error) {
	path := filepath.Join(dataDir, "clients.json")
	clients, err := readClients(path)
	if err != nil {
		return nil, err
	}
	return &Registry{path: path, clients: clients}, nil
}

// The listener runs after durable authorization changes and outside the lock.
// TouchLastSeen does not notify it because it does not change authorization.
func (registry *Registry) SetChangeListener(listener func(fingerprint string)) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.onChange = listener
}

func (registry *Registry) Add(name, fingerprint string) (Client, error) {
	if err := ValidateName(name); err != nil {
		return Client{}, err
	}
	if err := validateFingerprint(fingerprint); err != nil {
		return Client{}, err
	}
	var client Client
	err := registry.change(func(clients map[string]Client) (string, error) {
		if err := checkAvailable(clients, name, fingerprint); err != nil {
			return "", err
		}
		client = Client{Name: name, Fingerprint: fingerprint, Enabled: true, Created: time.Now().UTC()}
		clients[fingerprint] = client
		return fingerprint, nil
	})
	if err != nil {
		return Client{}, err
	}
	return client, nil
}

func (registry *Registry) Disable(fingerprint string) error {
	return registry.setEnabled(fingerprint, false)
}

func (registry *Registry) Enable(fingerprint string) error {
	return registry.setEnabled(fingerprint, true)
}

func (registry *Registry) Remove(fingerprint string) error {
	return registry.change(func(clients map[string]Client) (string, error) {
		if _, ok := clients[fingerprint]; !ok {
			return "", ErrNotFound
		}
		delete(clients, fingerprint)
		return fingerprint, nil
	})
}

func (registry *Registry) Lookup(fingerprint string) (Client, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	client, ok := registry.clients[fingerprint]
	return client, ok
}

func (registry *Registry) IsAllowed(fingerprint string) bool {
	client, ok := registry.Lookup(fingerprint)
	return ok && client.Enabled
}

func (registry *Registry) List() []Client {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return orderedClients(registry.clients)
}

func (registry *Registry) TouchLastSeen(fingerprint string, seen time.Time) error {
	if seen.IsZero() {
		return errors.New("registry: last seen time is required")
	}
	return registry.change(func(clients map[string]Client) (string, error) {
		client, ok := clients[fingerprint]
		if !ok {
			return "", ErrNotFound
		}
		if seen.After(client.LastSeen) {
			client.LastSeen = seen.UTC()
			clients[fingerprint] = client
		}
		return "", nil
	})
}

func (registry *Registry) ReportBuild(fingerprint, buildID string) error {
	if buildID != "" && !appinfo.IsValidBuildID(buildID) {
		return errors.New("registry: invalid build ID")
	}
	return registry.change(func(clients map[string]Client) (string, error) {
		client, ok := clients[fingerprint]
		if !ok {
			return "", ErrNotFound
		}
		client.BuildID = buildID
		clients[fingerprint] = client
		return "", nil
	})
}

func (registry *Registry) setEnabled(fingerprint string, enabled bool) error {
	return registry.change(func(clients map[string]Client) (string, error) {
		client, ok := clients[fingerprint]
		if !ok {
			return "", ErrNotFound
		}
		client.Enabled = enabled
		clients[fingerprint] = client
		return fingerprint, nil
	})
}

func (registry *Registry) change(update func(map[string]Client) (string, error)) error {
	registry.mu.Lock()
	fingerprint, err := registry.apply(update)
	listener := registry.onChange
	registry.mu.Unlock()
	if err != nil {
		return err
	}
	if listener != nil && fingerprint != "" {
		listener(fingerprint)
	}
	return nil
}

func (registry *Registry) apply(update func(map[string]Client) (string, error)) (string, error) {
	next := maps.Clone(registry.clients)
	fingerprint, err := update(next)
	if err != nil {
		return "", err
	}
	if maps.Equal(next, registry.clients) {
		return "", nil
	}
	if err := writeClients(registry.path, next); err != nil {
		return "", err
	}
	registry.clients = next
	return fingerprint, nil
}

func checkAvailable(clients map[string]Client, name, fingerprint string) error {
	if _, ok := clients[fingerprint]; ok {
		return ErrDuplicateFingerprint
	}
	for _, client := range clients {
		if strings.EqualFold(client.Name, name) {
			return ErrDuplicateName
		}
	}
	return nil
}

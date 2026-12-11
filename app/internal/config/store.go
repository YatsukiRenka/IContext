package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"icontext/internal/atomicfile"
)

var saveMu sync.Mutex

type serverFile struct {
	Server
	Secrets map[string]string `json:"secrets"`
}

type clientFile struct {
	Client
	Secrets map[string]string `json:"secrets"`
}

func LoadServer(dataDir string, protector Protector) (Server, error) {
	path := filepath.Join(dataDir, "server.json")
	file := serverFile{Server: DefaultServer()}
	load := struct {
		*serverFile
		Targets json.RawMessage `json:"targets"`
	}{serverFile: &file}
	found, err := readJSON(path, &load)
	if err != nil {
		return Server{}, err
	}
	if !found {
		return file.Server, nil
	}
	if load.Targets != nil {
		file.Targets = nil
		if err := json.Unmarshal(load.Targets, &file.Targets); err != nil {
			return Server{}, fmt.Errorf("load %s targets: %w", path, err)
		}
	}
	if err := unprotectFields(protector, serverSecrets(&file.Server), file.Secrets); err != nil {
		return Server{}, fmt.Errorf("load %s: %w", path, err)
	}
	file.Theme = file.Theme.OrSystem()
	file.Language = file.Language.OrSystem()
	file.Embedding = file.Embedding.WithDefaults()
	if file.Targets == nil {
		file.Targets = make(map[string]string)
	}
	if _, found := file.Targets["prometheus"]; !found {
		file.Targets["prometheus"] = "127.0.0.1:9090"
	}
	return file.Server, nil
}

func SaveServer(dataDir string, server Server, protector Protector) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	path := filepath.Join(dataDir, "server.json")
	theme, err := preservedTheme(path, server.Theme)
	if err != nil {
		return err
	}
	server.Theme = theme
	server.Language = server.Language.OrSystem()
	server.Embedding = server.Embedding.WithDefaults()
	secrets, err := protectFields(protector, serverSecrets(&server))
	if err != nil {
		return err
	}
	return writeJSON(path, serverFile{Server: server, Secrets: secrets})
}

func LoadClient(dataDir string, protector Protector) (Client, error) {
	path := filepath.Join(dataDir, "client.json")
	file := clientFile{Client: DefaultClient()}
	load := struct {
		*clientFile
		Listeners  json.RawMessage `json:"listeners"`
		AutoUpdate json.RawMessage `json:"auto_update"`
	}{clientFile: &file}
	found, err := readJSON(path, &load)
	if err != nil {
		return Client{}, err
	}
	if !found {
		return file.Client, nil
	}
	if load.Listeners != nil {
		file.Listeners = nil
		if err := json.Unmarshal(load.Listeners, &file.Listeners); err != nil {
			return Client{}, fmt.Errorf("load %s listeners: %w", path, err)
		}
	}
	if load.AutoUpdate == nil {
		file.AutoUpdate = true
	} else if err := json.Unmarshal(load.AutoUpdate, &file.AutoUpdate); err != nil {
		return Client{}, fmt.Errorf("load %s auto_update: %w", path, err)
	}
	if err := unprotectFields(protector, clientSecrets(&file.Client), file.Secrets); err != nil {
		return Client{}, fmt.Errorf("load %s: %w", path, err)
	}
	file.Theme = file.Theme.OrSystem()
	file.Language = file.Language.OrSystem()
	file.Embedding = file.Embedding.WithDefaults()
	return file.Client, nil
}

func SaveClient(dataDir string, client Client, protector Protector) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	path := filepath.Join(dataDir, "client.json")
	theme, err := preservedTheme(path, client.Theme)
	if err != nil {
		return err
	}
	client.Theme = theme
	client.Language = client.Language.OrSystem()
	client.Embedding = client.Embedding.WithDefaults()
	secrets, err := protectFields(protector, clientSecrets(&client))
	if err != nil {
		return err
	}
	return writeJSON(path, clientFile{Client: client, Secrets: secrets})
}

func readJSON(path string, value any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("config: read %s: %w", path, err)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return false, fmt.Errorf("config: decode %s: expected JSON object", path)
	}
	if err := json.Unmarshal(data, value); err != nil {
		return false, fmt.Errorf("config: decode %s: %w", path, err)
	}
	return true, nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", path, err)
	}
	if err := atomicfile.Write(path, append(data, '\n')); err != nil {
		return fmt.Errorf("config: save %s: %w", path, err)
	}
	return nil
}

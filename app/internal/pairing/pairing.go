package pairing

import (
	"encoding/json"
	"errors"
	"fmt"

	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
)

const Version = 1

type ServerState struct {
	CA            *pki.Identity
	Clients       *registry.Registry
	Relay         config.Relay
	Milvus        config.MilvusCredentials
	Embedding     config.EmbeddingConfig
	DiscoveryPort int
}

// File contains transfer secrets in plaintext and must not be used as disk config.
type File struct {
	Version       int        `json:"version"`
	ServerID      string     `json:"server_id"`
	CACertPEM     string     `json:"ca_cert_pem"`
	ClientCertPEM string     `json:"client_cert_pem"`
	ClientKeyPEM  string     `json:"client_key_pem"`
	DiscoveryPort int        `json:"discovery_port,omitempty"`
	Relay         Relay      `json:"relay"`
	Milvus        Milvus     `json:"milvus"`
	Embedding     *Embedding `json:"embedding,omitempty"`
}

type Relay struct {
	Addr      string `json:"addr"`
	Port      int    `json:"port"`
	Enabled   *bool  `json:"enabled,omitempty"`
	Token     string `json:"token"`
	SecretKey string `json:"secret_key"`
	ProxyName string `json:"proxy_name,omitempty"`
}

type Milvus struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

type Embedding struct {
	Provider         string `json:"provider"`
	APIKey           string `json:"api_key"`
	BaseURL          string `json:"base_url,omitempty"`
	Model            string `json:"model"`
	BatchSize        int    `json:"batch_size"`
	CustomExtensions string `json:"custom_extensions"`
	MCPPackage       string `json:"mcp_package"`
}

func embeddingFile(value config.EmbeddingConfig) *Embedding {
	value = value.WithDefaults()
	return &Embedding{Provider: value.Provider, APIKey: value.APIKey, BaseURL: value.BaseURL, Model: value.Model, BatchSize: value.BatchSize, CustomExtensions: value.CustomExtensions, MCPPackage: value.MCPPackage}
}

func (value Embedding) config() config.EmbeddingConfig {
	return config.EmbeddingConfig{Provider: value.Provider, APIKey: value.APIKey, BaseURL: value.BaseURL, Model: value.Model, BatchSize: value.BatchSize, CustomExtensions: value.CustomExtensions, MCPPackage: value.MCPPackage}.WithDefaults()
}

func Export(state ServerState, name string) ([]byte, error) {
	if state.Clients == nil {
		return nil, errors.New("pairing: client registry is required")
	}
	if err := registry.ValidateName(name); err != nil {
		return nil, err
	}
	client, err := pki.NewClient(state.CA, name)
	if err != nil {
		return nil, fmt.Errorf("pairing: issue client certificate: %w", err)
	}
	file, err := exportFile(state, client)
	if err != nil {
		return nil, err
	}
	if err := validateFile(file); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("pairing: encode file: %w", err)
	}
	if _, err := state.Clients.Add(name, pki.Fingerprint(client.Certificate)); err != nil {
		return nil, fmt.Errorf("pairing: register client: %w", err)
	}
	return append(data, '\n'), nil
}

func Import(data []byte) (config.Client, error) {
	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return config.Client{}, fmt.Errorf("pairing: decode file: %w", err)
	}
	if err := validateFile(file); err != nil {
		return config.Client{}, err
	}
	return clientConfig(file), nil
}

func exportFile(state ServerState, client *pki.Identity) (File, error) {
	caCert, _, err := state.CA.PEM()
	if err != nil {
		return File{}, fmt.Errorf("pairing: encode CA: %w", err)
	}
	cert, key, err := client.PEM()
	if err != nil {
		return File{}, fmt.Errorf("pairing: encode client: %w", err)
	}
	relayEnabled := state.Relay.Enabled
	relay := Relay{Enabled: &relayEnabled}
	if relayEnabled {
		relay = Relay{Addr: state.Relay.Addr, Port: state.Relay.Port, Enabled: &relayEnabled, Token: state.Relay.Token, SecretKey: state.Relay.SecretKey, ProxyName: state.Relay.ProxyName}
	}
	return File{
		Version: Version, ServerID: pki.ServerID(state.CA.Certificate),
		CACertPEM: string(caCert), ClientCertPEM: string(cert), ClientKeyPEM: string(key),
		DiscoveryPort: state.DiscoveryPort,
		Relay:         relay,
		Milvus:        Milvus{User: state.Milvus.User, Password: state.Milvus.Password},
		Embedding:     embeddingFile(state.Embedding),
	}, nil
}

func clientConfig(file File) config.Client {
	client := config.DefaultClient()
	client.ServerID = file.ServerID
	client.CACertPEM, client.ClientCertPEM, client.ClientKeyPEM = file.CACertPEM, file.ClientCertPEM, file.ClientKeyPEM
	relayEnabled := file.Relay.Enabled != nil && *file.Relay.Enabled || file.Relay.Enabled == nil && file.Relay.Addr != ""
	client.Relay = config.Relay{
		Addr: file.Relay.Addr, Port: file.Relay.Port, Enabled: relayEnabled,
		Token: file.Relay.Token, SecretKey: file.Relay.SecretKey,
		ProxyName: file.Relay.ProxyName,
	}
	if file.DiscoveryPort != 0 {
		client.DiscoveryPort = file.DiscoveryPort
	}
	client.Milvus = config.MilvusCredentials{User: file.Milvus.User, Password: file.Milvus.Password}
	if file.Embedding != nil {
		client.Embedding = file.Embedding.config()
	}
	return client
}

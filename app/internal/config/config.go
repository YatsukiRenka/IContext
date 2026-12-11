package config

import "time"

type Relay struct {
	Addr      string `json:"addr"`
	Port      int    `json:"port"`
	Enabled   bool   `json:"enabled"`
	ProxyName string `json:"proxy_name,omitempty"`
	Token     string `json:"-"`
	SecretKey string `json:"-"`
}

type MilvusCredentials struct {
	User     string `json:"user"`
	Password string `json:"-"`
}

type Language string

const (
	LanguageSystem Language = "system"
	LanguageEN     Language = "en"
	LanguageZH     Language = "zh-CN"
)

func (language Language) Valid() bool {
	return language == LanguageSystem || language == LanguageEN || language == LanguageZH
}

func (language Language) OrSystem() Language {
	if !language.Valid() {
		return LanguageSystem
	}
	return language
}

type EmbeddingConfig struct {
	Provider         string `json:"provider"`
	APIKey           string `json:"-"`
	BaseURL          string `json:"base_url,omitempty"`
	Model            string `json:"model"`
	BatchSize        int    `json:"batch_size"`
	CustomExtensions string `json:"custom_extensions"`
	MCPPackage       string `json:"mcp_package"`
}

func DefaultEmbedding() EmbeddingConfig {
	return EmbeddingConfig{Provider: "OpenAI", APIKey: "local-tei", Model: "papr-embed-code-1-0.6b", BatchSize: 64, CustomExtensions: ".mjs,.cjs,.mts,.cts", MCPPackage: "@zilliz/claude-context-mcp@0.1.16"}
}

func (embedding EmbeddingConfig) WithDefaults() EmbeddingConfig {
	defaults := DefaultEmbedding()
	if embedding.Provider == "" {
		embedding.Provider = defaults.Provider
	}
	if embedding.APIKey == "" {
		embedding.APIKey = defaults.APIKey
	}
	if embedding.Model == "" {
		embedding.Model = defaults.Model
	}
	if embedding.BatchSize <= 0 {
		embedding.BatchSize = defaults.BatchSize
	}
	if embedding.CustomExtensions == "" {
		embedding.CustomExtensions = defaults.CustomExtensions
	}
	if embedding.MCPPackage == "" {
		embedding.MCPPackage = defaults.MCPPackage
	}
	return embedding
}

type ServerPKI struct {
	CACertPEM     string `json:"ca_cert_pem"`
	CAKeyPEM      string `json:"-"`
	ServerCertPEM string `json:"server_cert_pem"`
	ServerKeyPEM  string `json:"-"`
}

type Server struct {
	Theme         Theme             `json:"theme"`
	Language      Language          `json:"language"`
	Embedding     EmbeddingConfig   `json:"embedding"`
	GatewayPort   int               `json:"gateway_port"`
	LANEnabled    bool              `json:"lan_enabled"`
	DiscoveryPort int               `json:"discovery_port"`
	Targets       map[string]string `json:"targets"`
	Relay         Relay             `json:"relay"`
	Milvus        MilvusCredentials `json:"milvus"`
	PKI           ServerPKI         `json:"pki"`
	Autostart     bool              `json:"autostart"`
}

type Listener struct {
	Port    int  `json:"port"`
	Enabled bool `json:"enabled"`
}

type Client struct {
	AutoUpdate         bool                `json:"auto_update"`
	FailedUpdateBuild  string              `json:"failed_update_build,omitempty"`
	FailedUpdateError  string              `json:"failed_update_error,omitempty"`
	UpdatedBuildID     string              `json:"updated_build_id,omitempty"`
	AutoRepairEnabled  bool                `json:"auto_repair_enabled"`
	AutoRepairFailures []AutoRepairFailure `json:"auto_repair_failures,omitempty"`
	IncompleteIndexes  []string            `json:"incomplete_indexes,omitempty"`
	CompletedIndexes   []IndexCompletion   `json:"completed_indexes,omitempty"`
	LastFolder         string              `json:"last_folder,omitempty"`
	Theme              Theme               `json:"theme"`
	Language           Language            `json:"language"`
	Embedding          EmbeddingConfig     `json:"embedding"`
	ServerID           string              `json:"server_id"`
	CACertPEM          string              `json:"ca_cert_pem"`
	ClientCertPEM      string              `json:"client_cert_pem"`
	ClientKeyPEM       string              `json:"-"`
	Relay              Relay               `json:"relay"`
	ManualLANAddresses []string            `json:"manual_lan_addresses"`
	Listeners          map[string]Listener `json:"listeners"`
	VisitorPort        int                 `json:"visitor_port"`
	DiscoveryPort      int                 `json:"discovery_port"`
	Milvus             MilvusCredentials   `json:"milvus"`
	Autostart          bool                `json:"autostart"`
}

type IndexCompletion struct {
	Path       string    `json:"path"`
	Files      int64     `json:"files"`
	Chunks     int64     `json:"chunks"`
	FinishedAt time.Time `json:"finished_at"`
}

type AutoRepairFailure struct {
	Path       string    `json:"path"`
	RetryAfter time.Time `json:"retry_after"`
	LastError  string    `json:"last_error"`
}

func DefaultServer() Server {
	return Server{
		Theme:         ThemeSystem,
		Language:      LanguageSystem,
		Embedding:     DefaultEmbedding(),
		GatewayPort:   27200,
		LANEnabled:    true,
		DiscoveryPort: 27201,
		Targets: map[string]string{
			"milvus":     "127.0.0.1:19530",
			"embed":      "127.0.0.1:8081",
			"grafana":    "127.0.0.1:3000",
			"prometheus": "127.0.0.1:9090",
		},
	}
}

func DefaultClient() Client {
	return Client{
		AutoRepairEnabled:  true,
		AutoUpdate:         true,
		Theme:              ThemeSystem,
		Language:           LanguageSystem,
		Embedding:          DefaultEmbedding(),
		ManualLANAddresses: []string{},
		VisitorPort:        27210,
		DiscoveryPort:      27201,
		Listeners: map[string]Listener{
			"milvus":  {Port: 19530, Enabled: true},
			"embed":   {Port: 8081, Enabled: true},
			"grafana": {Port: 3000, Enabled: false},
		},
	}
}

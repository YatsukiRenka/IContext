package serverui

import (
	"icontext/internal/config"
	"time"
)

type Result struct {
	OK        bool              `json:"ok"`
	Cancelled bool              `json:"cancelled"`
	Code      string            `json:"code,omitempty"`
	Error     string            `json:"error,omitempty"`
	Fields    map[string]string `json:"fields,omitempty"`
	Filename  string            `json:"filename,omitempty"`
}

type StatusView struct {
	State    string        `json:"state"`
	ServerID string        `json:"server_id"`
	ShortID  string        `json:"short_id"`
	Version  string        `json:"version"`
	BuildID  string        `json:"build_id"`
	Error    string        `json:"error"`
	Services []ServiceView `json:"services"`
	Clients  []ClientView  `json:"clients"`
}

type ServiceView struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Address   string `json:"address"`
	Detail    string `json:"detail"`
	LastError string `json:"last_error"`
}

type ClientView struct {
	Name        string     `json:"name"`
	Fingerprint string     `json:"fingerprint"`
	Enabled     bool       `json:"enabled"`
	Connected   bool       `json:"connected"`
	BuildID     string     `json:"build_id"`
	BuildState  string     `json:"build_state"`
	Path        string     `json:"path"`
	RemoteAddr  string     `json:"remote_addr"`
	RTTMillis   *float64   `json:"rtt_ms"`
	Streams     int        `json:"streams"`
	BytesUp     uint64     `json:"bytes_up"`
	BytesDown   uint64     `json:"bytes_down"`
	LastSeen    *time.Time `json:"last_seen"`
}

type SettingsView struct {
	Language           config.Language `json:"language"`
	EmbeddingProvider  string          `json:"embedding_provider"`
	EmbeddingModel     string          `json:"embedding_model"`
	EmbeddingBaseURL   string          `json:"embedding_base_url"`
	HasEmbeddingAPIKey bool            `json:"has_embedding_api_key"`
	EmbeddingBatchSize int             `json:"embedding_batch_size"`
	CustomExtensions   string          `json:"custom_extensions"`
	MCPPackage         string          `json:"mcp_package"`
	GatewayPort        int             `json:"gateway_port"`
	LANEnabled         bool            `json:"lan_enabled"`
	DiscoveryPort      int             `json:"discovery_port"`
	RelayAddr          string          `json:"relay_addr"`
	RelayPort          int             `json:"relay_port"`
	RelayEnabled       bool            `json:"relay_enabled"`
	HasRelayToken      bool            `json:"has_relay_token"`
	HasRelaySecret     bool            `json:"has_relay_secret"`
	MilvusUser         string          `json:"milvus_user"`
	HasPassword        bool            `json:"has_password"`
	Autostart          bool            `json:"autostart"`
	AutostartError     string          `json:"autostart_error"`
}

type SettingsUpdate struct {
	Language           config.Language `json:"language"`
	EmbeddingProvider  string          `json:"embedding_provider"`
	EmbeddingModel     string          `json:"embedding_model"`
	EmbeddingAPIKey    *string         `json:"embedding_api_key"`
	EmbeddingBaseURL   string          `json:"embedding_base_url"`
	EmbeddingBatchSize int             `json:"embedding_batch_size"`
	CustomExtensions   string          `json:"custom_extensions"`
	MCPPackage         string          `json:"mcp_package"`
	GatewayPort        int             `json:"gateway_port"`
	LANEnabled         bool            `json:"lan_enabled"`
	DiscoveryPort      int             `json:"discovery_port"`
	RelayAddr          string          `json:"relay_addr"`
	RelayPort          int             `json:"relay_port"`
	RelayEnabled       bool            `json:"relay_enabled"`
	RelayToken         *string         `json:"relay_token"`
	RelaySecret        *string         `json:"relay_secret"`
	MilvusUser         string          `json:"milvus_user"`
	Password           *string         `json:"milvus_password"`
	Autostart          bool            `json:"autostart"`
}

type LogView struct {
	Lines []string `json:"lines"`
	Error string   `json:"error"`
}

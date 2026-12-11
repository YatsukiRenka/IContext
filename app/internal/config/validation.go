package config

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func CloneServer(server Server) Server {
	server.Targets = maps.Clone(server.Targets)
	return server
}

func CloneClient(client Client) Client {
	client.Listeners = maps.Clone(client.Listeners)
	client.ManualLANAddresses = slices.Clone(client.ManualLANAddresses)
	client.IncompleteIndexes = slices.Clone(client.IncompleteIndexes)
	client.CompletedIndexes = slices.Clone(client.CompletedIndexes)
	client.AutoRepairFailures = slices.Clone(client.AutoRepairFailures)
	return client
}

func ValidateServer(server Server) error {
	if err := ValidateLanguage(server.Language); err != nil {
		return err
	}
	if err := ValidateEmbedding(server.Embedding); err != nil {
		return err
	}
	if err := ValidatePort("gateway", server.GatewayPort); err != nil {
		return err
	}
	if err := ValidatePort("discovery", server.DiscoveryPort); err != nil {
		return err
	}
	for name, address := range server.Targets {
		if err := validateTarget(name); err != nil {
			return err
		}
		if err := ValidateAddress("target "+name, address); err != nil {
			return err
		}
	}
	return ValidateRelay(server.Relay)
}

func ValidateClient(client Client) error {
	if err := ValidateLanguage(client.Language); err != nil {
		return err
	}
	if err := ValidateEmbedding(client.Embedding); err != nil {
		return err
	}
	if err := ValidatePort("visitor", client.VisitorPort); err != nil {
		return err
	}
	if err := ValidatePort("discovery", client.DiscoveryPort); err != nil {
		return err
	}
	ports := make(map[int]bool)
	if client.Relay.Enabled {
		ports[client.VisitorPort] = true
	}
	for name, listener := range client.Listeners {
		if err := validateListener(name, listener, ports); err != nil {
			return err
		}
	}
	for _, address := range client.ManualLANAddresses {
		if err := ValidateAddress("manual LAN", address); err != nil {
			return err
		}
	}
	return ValidateRelay(client.Relay)
}

func ValidateLanguage(language Language) error {
	if !language.Valid() {
		return fmt.Errorf("config: unsupported language %q", language)
	}
	return nil
}

func ValidateEmbedding(embedding EmbeddingConfig) error {
	if baseURL := strings.TrimSpace(embedding.BaseURL); baseURL != "" {
		parsed, err := url.Parse(baseURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return errors.New("config: embedding base URL must be a valid http or https URL")
		}
	}
	if strings.TrimSpace(embedding.Provider) == "" {
		return errors.New("config: embedding provider is required")
	}
	if strings.TrimSpace(embedding.Model) == "" {
		return errors.New("config: embedding model is required")
	}
	if embedding.BatchSize < 1 || embedding.BatchSize > 4096 {
		return errors.New("config: embedding batch size must be between 1 and 4096")
	}
	if strings.TrimSpace(embedding.CustomExtensions) == "" {
		return errors.New("config: embedding custom extensions are required")
	}
	if strings.TrimSpace(embedding.MCPPackage) == "" {
		return errors.New("config: embedding MCP package is required")
	}
	return nil
}

func validateListener(name string, listener Listener, ports map[int]bool) error {
	if err := validateTarget(name); err != nil {
		return err
	}
	if err := ValidatePort("listener "+name, listener.Port); err != nil {
		return err
	}
	if !listener.Enabled {
		return nil
	}
	if ports[listener.Port] {
		return errors.New("config: enabled listener ports and visitor port must be distinct")
	}
	ports[listener.Port] = true
	return nil
}

func ValidateRelay(relay Relay) error {
	if relay.ProxyName != "" {
		if err := validateTarget(relay.ProxyName); err != nil {
			return errors.New("config: relay proxy name must contain 1 to 255 printable ASCII bytes")
		}
	}
	if !relay.Enabled {
		return nil
	}
	if err := ValidateAddress("relay", net.JoinHostPort(relay.Addr, strconv.Itoa(relay.Port))); err != nil {
		return err
	}
	if relay.Token == "" || relay.SecretKey == "" {
		return errors.New("config: enabled relay requires token and STCP secret")
	}
	return nil
}

func ValidatePort(name string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("config: %s port must be between 1 and 65535", name)
	}
	return nil
}

func ValidateAddress(name, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || strings.ContainsAny(host, " /\\@?#\r\n\t") {
		return fmt.Errorf("config: %s address must be host:port", name)
	}
	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return fmt.Errorf("config: %s address has an invalid host", name)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("config: %s port must be numeric", name)
	}
	return ValidatePort(name, number)
}

func validateTarget(name string) error {
	if len(name) < 1 || len(name) > 255 {
		return errors.New("config: target names must contain 1 to 255 printable ASCII bytes")
	}
	for _, value := range []byte(name) {
		if value < 33 || value > 126 {
			return errors.New("config: target names must contain 1 to 255 printable ASCII bytes")
		}
	}
	return nil
}

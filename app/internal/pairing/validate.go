package pairing

import (
	"crypto/x509"
	"errors"
	"fmt"
	"strings"

	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
)

func validateFile(file File) error {
	if file.Version != Version {
		return fmt.Errorf("pairing: unsupported version %d (expected %d)", file.Version, Version)
	}
	if err := validateFields(file); err != nil {
		return err
	}
	ca, err := pki.ParseCA([]byte(file.CACertPEM))
	if err != nil {
		return fmt.Errorf("pairing: invalid CA certificate: %w", err)
	}
	if file.ServerID != pki.ServerID(ca) {
		return errors.New("pairing: server ID does not match CA certificate")
	}
	client, err := pki.ParseIdentity([]byte(file.ClientCertPEM), []byte(file.ClientKeyPEM))
	if err != nil {
		return fmt.Errorf("pairing: invalid client identity: %w", err)
	}
	return verifyClient(ca, client.Certificate)
}

func validateFields(file File) error {
	relayEnabled := file.Relay.Enabled != nil && *file.Relay.Enabled || file.Relay.Enabled == nil && file.Relay.Addr != ""
	fields := []struct{ name, value string }{
		{"server_id", file.ServerID},
		{"ca_cert_pem", file.CACertPEM},
		{"client_cert_pem", file.ClientCertPEM},
		{"client_key_pem", file.ClientKeyPEM},
		{"milvus.user", file.Milvus.User},
		{"milvus.password", file.Milvus.Password},
	}
	if relayEnabled {
		fields = append(fields,
			struct{ name, value string }{"relay.addr", file.Relay.Addr},
			struct{ name, value string }{"relay.token", file.Relay.Token},
			struct{ name, value string }{"relay.secret_key", file.Relay.SecretKey},
		)
	}
	for _, field := range fields {
		if field.value == "" {
			return fmt.Errorf("pairing: missing required field %s", field.name)
		}
	}
	if relayEnabled && strings.TrimSpace(file.Relay.Addr) == "" {
		return errors.New("pairing: relay.addr is required")
	}
	if file.Embedding != nil {
		if err := config.ValidateEmbedding(file.Embedding.config()); err != nil {
			return err
		}
	}
	if relayEnabled && (file.Relay.Port < 1 || file.Relay.Port > 65535) {
		return errors.New("pairing: relay.port must be between 1 and 65535")
	}
	if file.DiscoveryPort < 0 || file.DiscoveryPort > 65535 {
		return errors.New("pairing: discovery_port must be between 1 and 65535 when set")
	}
	if !relayEnabled {
		return nil
	}
	return config.ValidateRelay(config.Relay{Addr: file.Relay.Addr, Port: file.Relay.Port, Enabled: true, Token: file.Relay.Token, SecretKey: file.Relay.SecretKey, ProxyName: file.Relay.ProxyName})
}

func verifyClient(ca, client *x509.Certificate) error {
	if client.IsCA {
		return errors.New("pairing: client certificate must not be a CA")
	}
	if err := registry.ValidateName(client.Subject.CommonName); err != nil {
		return fmt.Errorf("pairing: invalid client name: %w", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	_, err := client.Verify(x509.VerifyOptions{
		Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	if err != nil {
		return fmt.Errorf("pairing: client certificate does not verify against CA: %w", err)
	}
	return nil
}

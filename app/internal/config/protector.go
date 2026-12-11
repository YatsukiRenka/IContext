package config

import (
	"encoding/base64"
	"errors"
	"fmt"
)

type Protector interface {
	Protect([]byte) ([]byte, error)
	Unprotect([]byte) ([]byte, error)
}

type DPAPIProtector struct{}

type secretField struct {
	name  string
	value *string
}

func protectFields(protector Protector, fields []secretField) (map[string]string, error) {
	if protector == nil {
		return nil, errors.New("config: protector is required")
	}
	secrets := make(map[string]string)
	for _, field := range fields {
		if *field.value == "" {
			continue
		}
		data, err := protector.Protect([]byte(*field.value))
		if err != nil {
			return nil, fmt.Errorf("config: protect %s: %w", field.name, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("config: protector returned empty ciphertext for %s", field.name)
		}
		secrets[field.name] = base64.StdEncoding.EncodeToString(data)
	}
	return secrets, nil
}

func unprotectFields(protector Protector, fields []secretField, secrets map[string]string) error {
	if protector == nil {
		return errors.New("config: protector is required")
	}
	for _, field := range fields {
		encoded := secrets[field.name]
		if encoded == "" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return fmt.Errorf("config: decode %s ciphertext: %w", field.name, err)
		}
		plain, err := protector.Unprotect(data)
		if err != nil {
			return fmt.Errorf("config: unprotect %s: %w", field.name, err)
		}
		*field.value = string(plain)
	}
	return nil
}

func commonSecrets(relay *Relay, milvus *MilvusCredentials) []secretField {
	return []secretField{
		{"relay_token", &relay.Token},
		{"relay_secret_key", &relay.SecretKey},
		{"milvus_password", &milvus.Password},
	}
}

func embeddingSecret(embedding *EmbeddingConfig) secretField {
	return secretField{"embedding_api_key", &embedding.APIKey}
}

func serverSecrets(server *Server) []secretField {
	return append(commonSecrets(&server.Relay, &server.Milvus),
		embeddingSecret(&server.Embedding),
		secretField{"ca_private_key", &server.PKI.CAKeyPEM},
		secretField{"server_private_key", &server.PKI.ServerKeyPEM},
	)
}

func clientSecrets(client *Client) []secretField {
	return append(commonSecrets(&client.Relay, &client.Milvus),
		embeddingSecret(&client.Embedding),
		secretField{"client_private_key", &client.ClientKeyPEM},
	)
}

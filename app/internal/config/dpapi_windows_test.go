package config_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"

	"icontext/internal/config"
)

func TestDPAPIRoundTrip(t *testing.T) {
	protector := config.DPAPIProtector{}
	for name, plain := range map[string][]byte{"text": []byte("fake-DPAPI-test-secret"), "binary": {0, 1, 128, 255}, "empty": nil} {
		t.Run(name, func(t *testing.T) {
			ciphertext, err := protector.Protect(plain)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Equal(ciphertext, plain) {
				t.Fatal("DPAPI returned plaintext")
			}
			got, err := protector.Unprotect(ciphertext)
			if err != nil || !bytes.Equal(got, plain) {
				t.Fatalf("DPAPI round trip failed: %v", err)
			}
			ciphertext[0] ^= 0xff
			if _, err := protector.Unprotect(ciphertext); err == nil {
				t.Fatal("DPAPI accepted tampered ciphertext")
			}
		})
	}
}

func TestEmbeddingAPIKeyDPAPIStorageRoundTrip(t *testing.T) {
	protector := config.DPAPIProtector{}
	embedding := config.DefaultEmbedding()
	embedding.APIKey, embedding.BaseURL = "fake-dpapi-embedding-api-key", "https://embed.example/v1"
	dir := t.TempDir()
	server, client := config.DefaultServer(), config.DefaultClient()
	server.Embedding, client.Embedding = embedding, embedding
	if err := config.SaveServer(dir, server, protector); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveClient(dir, client, protector); err != nil {
		t.Fatal(err)
	}
	loadedServer, err := config.LoadServer(dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	loadedClient, err := config.LoadClient(dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	if loadedServer.Embedding != embedding || loadedClient.Embedding != embedding {
		t.Fatal("DPAPI storage changed embedding configuration")
	}
	for _, name := range []string{"server.json", "client.json"} {
		data := readFile(t, filepath.Join(dir, name))
		if bytes.Contains(data, []byte(embedding.APIKey)) {
			t.Fatal("configuration contains a plaintext embedding API key")
		}
		var disk struct {
			Secrets map[string]string
		}
		if err := json.Unmarshal(data, &disk); err != nil {
			t.Fatal(err)
		}
		ciphertext, err := base64.StdEncoding.DecodeString(disk.Secrets["embedding_api_key"])
		if err != nil || len(ciphertext) == 0 {
			t.Fatalf("missing protected embedding API key: %v", err)
		}
		plain, err := protector.Unprotect(ciphertext)
		if err != nil || string(plain) != embedding.APIKey {
			t.Fatalf("stored embedding API key did not decrypt: %v", err)
		}
	}
}

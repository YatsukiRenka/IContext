package config_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/config"
	"icontext/internal/pki"
)

type fakeProtector struct{}

func (fakeProtector) Protect(plain []byte) ([]byte, error) {
	data := append([]byte("fake-protected:"), plain...)
	for index := len("fake-protected:"); index < len(data); index++ {
		data[index] ^= 0xa5
	}
	return data, nil
}

func (fakeProtector) Unprotect(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte("fake-protected:")) {
		return nil, errors.New("invalid fake ciphertext")
	}
	plain := bytes.Clone(data[len("fake-protected:"):])
	for index := range plain {
		plain[index] ^= 0xa5
	}
	return plain, nil
}

type failingProtector struct{}

func (failingProtector) Protect([]byte) ([]byte, error) {
	return nil, errors.New("fake protection failure")
}

func (failingProtector) Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("fake unprotection failure")
}

func TestDefaultsWhenMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing-data")
	server, err := config.LoadServer(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	client, err := config.LoadClient(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if server.GatewayPort != 27200 || server.DiscoveryPort != 27201 {
		t.Fatal("incorrect server default ports")
	}
	wantTargets := map[string]string{
		"milvus": "127.0.0.1:19530", "embed": "127.0.0.1:8081", "grafana": "127.0.0.1:3000",
		"prometheus": "127.0.0.1:9090",
	}
	if !reflect.DeepEqual(server.Targets, wantTargets) {
		t.Fatalf("default targets = %v", server.Targets)
	}
	wantListeners := map[string]config.Listener{
		"milvus":  {Port: 19530, Enabled: true},
		"embed":   {Port: 8081, Enabled: true},
		"grafana": {Port: 3000, Enabled: false},
	}
	if client.VisitorPort != 27210 || !reflect.DeepEqual(client.Listeners, wantListeners) {
		t.Fatalf("default client listeners = %v, visitor = %d", client.Listeners, client.VisitorPort)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("loading defaults created data directory: %v", err)
	}
}

func TestValidateLanguageBoundaries(t *testing.T) {
	for _, language := range []config.Language{config.LanguageSystem, config.LanguageEN, config.LanguageZH} {
		if err := config.ValidateLanguage(language); err != nil {
			t.Fatalf("supported language %q rejected: %v", language, err)
		}
	}
	for _, language := range []config.Language{"", "en-US", "zh-cn", "EN", " en", "en ", "system\n", "fr"} {
		if err := config.ValidateLanguage(language); err == nil {
			t.Errorf("unsupported language %q accepted", language)
		}
	}
}

func TestValidateEmbeddingBoundaries(t *testing.T) {
	tests := []struct {
		name      string
		change    func(*config.EmbeddingConfig)
		wantError bool
	}{
		{"default", func(*config.EmbeddingConfig) {}, false},
		{"empty API key", func(value *config.EmbeddingConfig) { value.APIKey = "" }, false},
		{"http URL", func(value *config.EmbeddingConfig) { value.BaseURL = "http://127.0.0.1:11434/v1" }, false},
		{"https URL", func(value *config.EmbeddingConfig) { value.BaseURL = "https://embed.example/custom/v1/" }, false},
		{"relative URL", func(value *config.EmbeddingConfig) { value.BaseURL = "embed.example/v1" }, true},
		{"unsupported URL scheme", func(value *config.EmbeddingConfig) { value.BaseURL = "ftp://embed.example/v1" }, true},
		{"URL without host", func(value *config.EmbeddingConfig) { value.BaseURL = "https:///v1" }, true},
		{"malformed URL", func(value *config.EmbeddingConfig) { value.BaseURL = "http://[invalid" }, true},
		{"minimum batch", func(value *config.EmbeddingConfig) { value.BatchSize = 1 }, false},
		{"maximum batch", func(value *config.EmbeddingConfig) { value.BatchSize = 4096 }, false},
		{"negative batch", func(value *config.EmbeddingConfig) { value.BatchSize = -1 }, true},
		{"zero batch", func(value *config.EmbeddingConfig) { value.BatchSize = 0 }, true},
		{"batch above maximum", func(value *config.EmbeddingConfig) { value.BatchSize = 4097 }, true},
		{"empty provider", func(value *config.EmbeddingConfig) { value.Provider = "" }, true},
		{"blank provider", func(value *config.EmbeddingConfig) { value.Provider = " \t" }, true},
		{"empty model", func(value *config.EmbeddingConfig) { value.Model = "" }, true},
		{"blank model", func(value *config.EmbeddingConfig) { value.Model = " \t" }, true},
		{"empty extensions", func(value *config.EmbeddingConfig) { value.CustomExtensions = "" }, true},
		{"blank extensions", func(value *config.EmbeddingConfig) { value.CustomExtensions = " \t" }, true},
		{"empty package", func(value *config.EmbeddingConfig) { value.MCPPackage = "" }, true},
		{"blank package", func(value *config.EmbeddingConfig) { value.MCPPackage = " \t" }, true},
		{"empty config", func(value *config.EmbeddingConfig) { *value = config.EmbeddingConfig{} }, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := config.DefaultEmbedding()
			test.change(&value)
			if err := config.ValidateEmbedding(value); (err != nil) != test.wantError {
				t.Fatalf("ValidateEmbedding error = %v, want error %t", err, test.wantError)
			}
		})
	}
}

func TestConfiguredMapsReplaceDefaults(t *testing.T) {
	dir := t.TempDir()
	server := config.DefaultServer()
	server.Targets = map[string]string{}
	client := config.DefaultClient()
	client.Listeners = map[string]config.Listener{"embed": {Port: 8092, Enabled: true}}
	if err := config.SaveServer(dir, server, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveClient(dir, client, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	loadedServer, err := config.LoadServer(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	loadedClient, err := config.LoadClient(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	wantTargets := map[string]string{"prometheus": "127.0.0.1:9090"}
	if !reflect.DeepEqual(loadedServer.Targets, wantTargets) || !reflect.DeepEqual(loadedClient.Listeners, client.Listeners) {
		t.Fatal("explicit maps changed beyond the Prometheus migration")
	}
}

func TestServerRoundTripAndEncryptedSecrets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	want := serverFixture(t)
	if err := config.SaveServer(dir, want, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadServer(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("server configuration changed during round trip")
	}
	assertEncrypted(t, filepath.Join(dir, "server.json"), []string{
		want.Relay.Token, want.Relay.SecretKey, want.Milvus.Password, want.Embedding.APIKey, want.PKI.CAKeyPEM, want.PKI.ServerKeyPEM,
	})
	want.GatewayPort++
	if err := config.SaveServer(dir, want, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	got, err = config.LoadServer(dir, fakeProtector{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("replacement did not round trip: %v", err)
	}
	assertNoTempFiles(t, dir)
}

func TestClientRoundTripAndEncryptedSecrets(t *testing.T) {
	dir := t.TempDir()
	want := clientFixture(t)
	if err := config.SaveClient(dir, want, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadClient(dir, fakeProtector{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("client configuration changed during round trip: %v", err)
	}
	assertEncrypted(t, filepath.Join(dir, "client.json"), []string{
		want.Relay.Token, want.Relay.SecretKey, want.Milvus.Password, want.Embedding.APIKey, want.ClientKeyPEM,
	})
	want.VisitorPort++
	if err := config.SaveClient(dir, want, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	got, err = config.LoadClient(dir, fakeProtector{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("client replacement did not round trip: %v", err)
	}
	assertNoTempFiles(t, dir)
}

func TestCorruptJSONDoesNotOverwrite(t *testing.T) {
	for _, name := range []string{"server", "client"} {
		t.Run(name, func(t *testing.T) {
			for _, data := range []string{`{broken`, `null`, `[]`, `{"relay":42}`} {
				assertCorruptConfigPreserved(t, name, []byte(data))
			}
		})
	}
}

func TestProtectFailurePreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	server, client := serverFixture(t), clientFixture(t)
	if err := config.SaveServer(dir, server, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveClient(dir, client, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"server", "client"} {
		path := filepath.Join(dir, name+".json")
		before := readFile(t, path)
		var err error
		if name == "server" {
			err = config.SaveServer(dir, server, failingProtector{})
		} else {
			err = config.SaveClient(dir, client, failingProtector{})
		}
		if err == nil || !bytes.Equal(readFile(t, path), before) {
			t.Fatalf("%s save did not preserve file after protection failure: %v", name, err)
		}
	}
	assertNoTempFiles(t, dir)
}

func TestInvalidCiphertextAndMissingProtectorRejected(t *testing.T) {
	dir := t.TempDir()
	if err := config.SaveServer(dir, serverFixture(t), fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadServer(dir, nil); err == nil {
		t.Fatal("load accepted a missing protector")
	}
	if err := config.SaveClient(dir, config.DefaultClient(), nil); err == nil {
		t.Fatal("save accepted a missing protector")
	}
	path := filepath.Join(dir, "server.json")
	var disk map[string]json.RawMessage
	if err := json.Unmarshal(readFile(t, path), &disk); err != nil {
		t.Fatal(err)
	}
	for _, encoded := range []string{"not base64!", base64.StdEncoding.EncodeToString([]byte("invalid ciphertext"))} {
		secrets, err := json.Marshal(map[string]string{"relay_token": encoded})
		if err != nil {
			t.Fatal(err)
		}
		disk["secrets"] = secrets
		data, err := json.Marshal(disk)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, data)
		_, err = config.LoadServer(dir, fakeProtector{})
		if err == nil || !strings.Contains(err.Error(), "relay_token") || !bytes.Equal(readFile(t, path), data) {
			t.Fatalf("invalid ciphertext was accepted or modified: %v", err)
		}
	}
}

func assertCorruptConfigPreserved(t *testing.T, name string, data []byte) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name+".json")
	writeFile(t, path, data)
	var err error
	if name == "server" {
		_, err = config.LoadServer(dir, fakeProtector{})
	} else {
		_, err = config.LoadClient(dir, fakeProtector{})
	}
	if err == nil || !strings.Contains(err.Error(), "decode") || !strings.Contains(err.Error(), name+".json") {
		t.Fatalf("corrupt JSON error is unclear: %v", err)
	}
	if !bytes.Equal(readFile(t, path), data) {
		t.Fatal("loading corrupt JSON changed the file")
	}
	assertNoTempFiles(t, dir)
}

func assertEncrypted(t *testing.T, path string, values []string) {
	t.Helper()
	data := readFile(t, path)
	for _, secret := range values {
		encoded, err := json.Marshal(secret)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(secret)) || bytes.Contains(data, encoded) {
			t.Fatal("file contains a plaintext secret")
		}
	}
	var disk struct {
		Secrets map[string]string `json:"secrets"`
	}
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	if len(disk.Secrets) != len(values) {
		t.Fatalf("protected field count = %d; want %d", len(disk.Secrets), len(values))
	}
	for _, encoded := range disk.Secrets {
		ciphertext, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (fakeProtector{}).Unprotect(ciphertext); err != nil {
			t.Fatal(err)
		}
	}
}

func serverFixture(t *testing.T) config.Server {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	server, err := pki.NewServer(ca)
	if err != nil {
		t.Fatal(err)
	}
	caCert, caKey := pemBytes(t, ca)
	serverCert, serverKey := pemBytes(t, server)
	value := config.DefaultServer()
	value.GatewayPort, value.DiscoveryPort, value.LANEnabled = 28000, 28001, false
	value.Targets["embed"] = "127.0.0.1:8181"
	value.Embedding.APIKey = "fake-embedding-key-999"
	value.Embedding.BaseURL = "https://embed.example/custom/v1/"
	value.Relay = config.Relay{Addr: "relay.invalid", Port: 7000, Enabled: true, Token: "fake-relay-token-123", SecretKey: "fake-stcp-secret-456"}
	value.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-milvus-password-789"}
	value.PKI = config.ServerPKI{CACertPEM: string(caCert), CAKeyPEM: string(caKey), ServerCertPEM: string(serverCert), ServerKeyPEM: string(serverKey)}
	value.Autostart = true
	return value
}

func clientFixture(t *testing.T) config.Client {
	t.Helper()
	server := serverFixture(t)
	ca, err := pki.ParseIdentity([]byte(server.PKI.CACertPEM), []byte(server.PKI.CAKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	client, err := pki.NewClient(ca, "test-client")
	if err != nil {
		t.Fatal(err)
	}
	cert, key := pemBytes(t, client)
	value := config.DefaultClient()
	value.ServerID = pki.ServerID(ca.Certificate)
	value.CACertPEM, value.ClientCertPEM, value.ClientKeyPEM = server.PKI.CACertPEM, string(cert), string(key)
	value.Relay, value.Milvus = server.Relay, server.Milvus
	value.Embedding = server.Embedding
	value.ManualLANAddresses = []string{"192.0.2.10:28000"}
	value.Listeners["grafana"] = config.Listener{Port: 3333, Enabled: true}
	value.VisitorPort, value.Autostart = 28010, true
	return value
}

func pemBytes(t *testing.T, identity *pki.Identity) ([]byte, []byte) {
	t.Helper()
	cert, key, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".*.tmp"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}

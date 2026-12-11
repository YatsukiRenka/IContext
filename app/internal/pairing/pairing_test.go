package pairing_test

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/config"
	"icontext/internal/pairing"
	"icontext/internal/pki"
	"icontext/internal/registry"
)

func TestExportImportRoundTrip(t *testing.T) {
	state := newState(t)
	data, err := pairing.Export(state, "Laptop_1")
	if err != nil {
		t.Fatal(err)
	}
	var file pairing.File
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Version != 1 || file.ServerID != pki.ServerID(state.CA.Certificate) {
		t.Fatal("incorrect pairing version or server ID")
	}
	client, err := pairing.Import(data)
	if err != nil {
		t.Fatal(err)
	}
	if client.ServerID != file.ServerID || client.CACertPEM != file.CACertPEM || client.ClientCertPEM != file.ClientCertPEM || client.ClientKeyPEM != file.ClientKeyPEM {
		t.Fatal("import changed certificate data")
	}
	if client.Relay != state.Relay || client.Milvus != state.Milvus {
		t.Fatal("import changed relay or Milvus credentials")
	}
	if client.VisitorPort != 27210 || client.Listeners["grafana"].Enabled {
		t.Fatal("import did not preserve client defaults")
	}
	identity, err := pki.ParseIdentity([]byte(client.ClientCertPEM), []byte(client.ClientKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	entry, found := state.Clients.Lookup(pki.Fingerprint(identity.Certificate))
	if !found || !entry.Enabled || entry.Name != "Laptop_1" || identity.Certificate.Subject.CommonName != entry.Name {
		t.Fatal("export did not register the issued client")
	}
	if _, err := pki.ClientTLSConfig([]byte(client.CACertPEM), []byte(client.ClientCertPEM), []byte(client.ClientKeyPEM)); err != nil {
		t.Fatal(err)
	}
	assertStoredClient(t, client)
	_, caKey := pemBytes(t, state.CA)
	encodedCAKey, err := json.Marshal(string(caKey))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, caKey) || bytes.Contains(data, encodedCAKey) {
		t.Fatal("pairing file contains the CA private key")
	}
}

func TestImportRejectsTamperedCAAndCertificate(t *testing.T) {
	_, original := exportedFile(t)
	t.Run("corrupted CA signature", func(t *testing.T) {
		file := original
		file.CACertPEM = tamperSignature(t, file.CACertPEM)
		assertRejected(t, file, "invalid CA")
	})
	t.Run("corrupted client signature", func(t *testing.T) {
		file := original
		file.ClientCertPEM = tamperSignature(t, file.ClientCertPEM)
		assertRejected(t, file, "certificate")
	})
	t.Run("foreign CA and matching server ID", func(t *testing.T) {
		file := original
		ca := newCA(t)
		cert, _ := pemBytes(t, ca)
		file.CACertPEM, file.ServerID = string(cert), pki.ServerID(ca.Certificate)
		assertRejected(t, file, "certificate")
	})
	t.Run("foreign client and matching key", func(t *testing.T) {
		file := original
		client, err := pki.NewClient(newCA(t), "Laptop")
		if err != nil {
			t.Fatal(err)
		}
		cert, key := pemBytes(t, client)
		file.ClientCertPEM, file.ClientKeyPEM = string(cert), string(key)
		assertRejected(t, file, "certificate")
	})
}

func TestImportRejectsUnknownVersion(t *testing.T) {
	_, file := exportedFile(t)
	for _, version := range []int{0, -1, 2, 99} {
		file.Version = version
		assertRejected(t, file, "unsupported version")
	}
}

func TestImportRejectsMissingFields(t *testing.T) {
	_, original := exportedFile(t)
	cases := []struct {
		name   string
		remove func(*pairing.File)
	}{
		{"server_id", func(file *pairing.File) { file.ServerID = "" }},
		{"ca_cert_pem", func(file *pairing.File) { file.CACertPEM = "" }},
		{"client_cert_pem", func(file *pairing.File) { file.ClientCertPEM = "" }},
		{"client_key_pem", func(file *pairing.File) { file.ClientKeyPEM = "" }},
		{"relay.addr", func(file *pairing.File) { file.Relay.Addr = "" }},
		{"relay.port", func(file *pairing.File) { file.Relay.Port = 0 }},
		{"relay.token", func(file *pairing.File) { file.Relay.Token = "" }},
		{"relay.secret_key", func(file *pairing.File) { file.Relay.SecretKey = "" }},
		{"milvus.user", func(file *pairing.File) { file.Milvus.User = "" }},
		{"milvus.password", func(file *pairing.File) { file.Milvus.Password = "" }},
	}
	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			file := original
			scenario.remove(&file)
			assertRejected(t, file, scenario.name)
		})
	}
}

func TestImportRejectsWrongServerIDKeyAndUsage(t *testing.T) {
	state, original := exportedFile(t)
	t.Run("server ID", func(t *testing.T) {
		file := original
		file.ServerID = "0" + file.ServerID[1:]
		if file.ServerID == original.ServerID {
			file.ServerID = "1" + file.ServerID[1:]
		}
		assertRejected(t, file, "server ID")
	})
	t.Run("private key", func(t *testing.T) {
		file := original
		_, key := pemBytes(t, newCA(t))
		file.ClientKeyPEM = string(key)
		assertRejected(t, file, "do not match")
	})
	t.Run("server certificate", func(t *testing.T) {
		file := original
		server, err := pki.NewServer(state.CA)
		if err != nil {
			t.Fatal(err)
		}
		cert, key := pemBytes(t, server)
		file.ClientCertPEM, file.ClientKeyPEM = string(cert), string(key)
		assertRejected(t, file, "certificate")
	})
	for _, port := range []int{-1, 65536} {
		file := original
		file.Relay.Port = port
		assertRejected(t, file, "relay.port")
	}
}

func TestDuplicateExportLeavesRegistryUnchanged(t *testing.T) {
	state := newState(t)
	if _, err := pairing.Export(state, "Laptop"); err != nil {
		t.Fatal(err)
	}
	before := state.Clients.List()
	notified := false
	state.Clients.SetChangeListener(func(string) { notified = true })
	for _, name := range []string{"Laptop", "laptop"} {
		data, err := pairing.Export(state, name)
		if !errors.Is(err, registry.ErrDuplicateName) || data != nil {
			t.Fatalf("duplicate export: returned bytes=%v error=%v", data != nil, err)
		}
	}
	if !reflect.DeepEqual(state.Clients.List(), before) || notified {
		t.Fatal("duplicate export changed registry or notified listener")
	}
}

func TestFailedExportDoesNotRegisterClient(t *testing.T) {
	state := newState(t)
	state.Milvus.Password = ""
	data, err := pairing.Export(state, "Laptop")
	if err == nil || data != nil || len(state.Clients.List()) != 0 {
		t.Fatal("invalid settings changed registry")
	}
	state = newState(t)
	state.CA = nil
	if _, err := pairing.Export(state, "Laptop"); err == nil || len(state.Clients.List()) != 0 {
		t.Fatal("missing CA changed registry")
	}
}

func TestLANOnlyExportImportOmitsDisabledRelayCredentials(t *testing.T) {
	state := newState(t)
	state.Relay.Enabled = false
	state.Relay.ProxyName = "disabled-private-proxy"
	data, err := pairing.Export(state, "LANLaptop")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{state.Relay.Addr, state.Relay.Token, state.Relay.SecretKey, state.Relay.ProxyName} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("LAN-only pairing exposed disabled relay configuration")
		}
	}
	var file pairing.File
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Relay.Enabled == nil || *file.Relay.Enabled || file.Relay.Addr != "" || file.Relay.Port != 0 || file.Relay.Token != "" || file.Relay.SecretKey != "" || file.Relay.ProxyName != "" {
		t.Fatal("LAN-only pairing retained disabled relay fields")
	}
	client, err := pairing.Import(data)
	if err != nil {
		t.Fatal(err)
	}
	if client.Relay != (config.Relay{}) || client.Milvus != state.Milvus || client.ServerID == "" {
		t.Fatal("LAN-only pairing did not preserve identity and Milvus credentials")
	}
	assertStoredClient(t, client)
}

func TestImportVersionOneWithoutRelayEnabledOrEmbedding(t *testing.T) {
	state, file := exportedFile(t)
	file.Relay.Enabled, file.Embedding, file.DiscoveryPort = nil, nil, 0
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"enabled"`)) || bytes.Contains(data, []byte(`"embedding"`)) {
		t.Fatal("legacy fixture contains optional fields")
	}
	client, err := pairing.Import(data)
	if err != nil {
		t.Fatal(err)
	}
	if client.Relay != state.Relay || client.Embedding != config.DefaultEmbedding() || client.DiscoveryPort != config.DefaultClient().DiscoveryPort {
		t.Fatal("legacy pairing did not preserve relay and defaults")
	}
	assertStoredClient(t, client)
}

func TestEmbeddingExportImportRoundTrip(t *testing.T) {
	state := newState(t)
	state.Embedding = config.EmbeddingConfig{
		Provider: "OpenAI-compatible", APIKey: "fake-pairing-embedding-api-key", BaseURL: "https://embed.example/custom/v1/",
		Model: "text-embedding-3-small", BatchSize: 32, CustomExtensions: ".go,.ts", MCPPackage: "@example/context-mcp",
	}
	data, err := pairing.Export(state, "EmbeddingLaptop")
	if err != nil {
		t.Fatal(err)
	}
	var file pairing.File
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Embedding == nil || file.Embedding.BaseURL != state.Embedding.BaseURL || file.Embedding.APIKey != state.Embedding.APIKey {
		t.Fatal("pairing omitted external embedding credentials")
	}
	client, err := pairing.Import(data)
	if err != nil {
		t.Fatal(err)
	}
	if client.Embedding != state.Embedding {
		t.Fatal("pairing changed embedding configuration")
	}
	assertStoredClient(t, client)
}

func assertStoredClient(t *testing.T, client config.Client) {
	t.Helper()
	dir := t.TempDir()
	if err := config.SaveClient(dir, client, testProtector{}); err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadClient(dir, testProtector{})
	if err != nil || !reflect.DeepEqual(client, got) {
		t.Fatalf("imported client did not survive protected storage: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{client.ClientKeyPEM, client.Relay.Token, client.Relay.SecretKey, client.Milvus.Password, client.Embedding.APIKey} {
		if secret == "" {
			continue
		}
		encoded, err := json.Marshal(secret)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(secret)) || bytes.Contains(data, encoded) {
			t.Fatal("imported secret was not reprotected for client storage")
		}
	}
}

func assertRejected(t *testing.T, file pairing.File, fragment string) {
	t.Helper()
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairing.Import(data); err == nil || !strings.Contains(err.Error(), fragment) {
		t.Fatalf("want rejection containing %q; got %v", fragment, err)
	}
}

func tamperSignature(t *testing.T, value string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		t.Fatal("invalid test certificate")
	}
	block.Bytes[len(block.Bytes)-1] ^= 1
	return string(pem.EncodeToMemory(block))
}

func exportedFile(t *testing.T) (pairing.ServerState, pairing.File) {
	t.Helper()
	state := newState(t)
	data, err := pairing.Export(state, "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	var file pairing.File
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return state, file
}

func newState(t *testing.T) pairing.ServerState {
	t.Helper()
	store, err := registry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := config.DefaultServer()
	server.Relay = config.Relay{Addr: "relay.invalid", Port: 7000, Enabled: true, Token: "fake-pairing-token-123", SecretKey: "fake-pairing-secret-456"}
	server.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-pairing-password-789"}
	return pairing.ServerState{CA: newCA(t), Clients: store, Relay: server.Relay, Milvus: server.Milvus}
}

func newCA(t *testing.T) *pki.Identity {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func pemBytes(t *testing.T, identity *pki.Identity) ([]byte, []byte) {
	t.Helper()
	cert, key, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

type testProtector struct{}

func (testProtector) Protect(plain []byte) ([]byte, error) {
	data := bytes.Clone(plain)
	for index := range data {
		data[index] ^= 0xa5
	}
	return data, nil
}

func (protector testProtector) Unprotect(data []byte) ([]byte, error) {
	return protector.Protect(data)
}

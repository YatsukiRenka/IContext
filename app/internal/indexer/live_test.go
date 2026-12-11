package indexer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/mcpreg"
)

func TestLiveIndex(t *testing.T) {
	if os.Getenv("ICONTEXT_TEST_INDEX_LIVE") != "1" {
		t.Skip("set ICONTEXT_TEST_INDEX_LIVE=1 and supply the three indexing credentials to run")
	}
	address, token, embedding := os.Getenv("ICONTEXT_TEST_MILVUS_ADDRESS"), os.Getenv("ICONTEXT_TEST_MILVUS_TOKEN"), os.Getenv("ICONTEXT_TEST_EMBED_URL")
	if address == "" || token == "" || embedding == "" {
		t.Fatal("live indexing requires ICONTEXT_TEST_MILVUS_ADDRESS, ICONTEXT_TEST_MILVUS_TOKEN, and ICONTEXT_TEST_EMBED_URL")
	}
	path := copyLivePKI(t)
	settings := config.DefaultClient()
	user, password, found := strings.Cut(token, ":")
	if !found {
		user, password = "", token
	}
	settings.Milvus = config.MilvusCredentials{User: user, Password: password}
	base := strings.TrimRight(embedding, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	command := func(environment []string) *exec.Cmd {
		environment = append(indexEnvironment(environment), "MILVUS_ADDRESS="+address, "MILVUS_TOKEN="+token, "OPENAI_BASE_URL="+base)
		return mcpCommand(environment, settings.Embedding.MCPPackage)
	}
	indexer := New(Options{Settings: func() config.Client { return settings }, Ready: func() Readiness { return Readiness{true, true, true} }, Command: command})
	t.Cleanup(func() {
		indexer.Close()
		clearLiveIndex(t, command, settings, path)
		if _, remains := readSnapshot(indexer.options.SnapshotPath)[path]; remains {
			t.Error("clear_index left a local snapshot entry for the temporary codebase")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	if indexer.Start(ctx, []string{path}, false) != nil {
		t.Fatal("live index could not start; check Node.js and local service configuration")
	}
	for {
		status := indexer.Status()
		if terminal(status) {
			if status.State != Done || status.Chunks <= 0 {
				t.Fatal("live index did not complete with nonzero chunks")
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("live index timed out")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func copyLivePKI(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pki")
	if os.Mkdir(path, 0700) != nil {
		t.Fatal("cannot create temporary codebase")
	}
	for _, name := range []string{"pki.go", "pem.go", "tls.go"} {
		data, err := os.ReadFile(filepath.Join("..", "pki", name))
		if err != nil || os.WriteFile(filepath.Join(path, name), data, 0600) != nil {
			t.Fatal("cannot copy PKI source to temporary codebase")
		}
	}
	return path
}

func clearLiveIndex(t *testing.T, command func([]string) *exec.Cmd, settings config.Client, path string) {
	t.Helper()
	environment, _ := mcpreg.Environment(settings)
	environment = indexEnvironment(environment)
	child, err := startProcess(command(environment))
	if err != nil {
		t.Error("cannot start MCP for live index cleanup")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, child.Close)
	client := newRPC(child)
	defer func() { stop(); child.Close(); close(client.stop); <-client.done }()
	if client.initialize(ctx) != nil {
		t.Error("cannot initialize MCP for live index cleanup")
		return
	}
	result, err := client.tool(ctx, "clear_index", map[string]string{"path": path})
	if err != nil || result.failed() {
		t.Error("clear_index failed for the temporary live codebase")
	}
}

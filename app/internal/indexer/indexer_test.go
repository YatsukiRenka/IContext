package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/mcpreg"
)

type fixture struct {
	indexer  *Indexer
	path     string
	snapshot string
	settings config.Client
	mu       sync.Mutex
	logs     []string
}

func newFixture(t *testing.T, scenario string) *fixture {
	t.Helper()
	root := t.TempDir()
	fixture := &fixture{path: filepath.Join(root, "project space"), snapshot: filepath.Join(root, "snapshot.json"), settings: config.DefaultClient()}
	if err := os.Mkdir(fixture.path, 0700); err != nil {
		t.Fatal(err)
	}
	fixture.settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-private-password"}
	fixture.indexer = New(Options{
		Settings:     func() config.Client { return fixture.settings },
		Ready:        func() Readiness { return Readiness{true, true, true} },
		SnapshotPath: fixture.snapshot, ProfilePath: root, PollInterval: 10 * time.Millisecond,
		LookPath: func(name string) (string, error) { return name, nil },
		Command: func(environment []string) *exec.Cmd {
			return fixtureCommand(environment, scenario, fixture.snapshot, fixture.path)
		},
		Log: func(line string) {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			fixture.logs = append(fixture.logs, line)
		},
	})
	t.Cleanup(fixture.indexer.Close)
	return fixture
}

func waitStatus(t *testing.T, indexer *Indexer, condition func(Status) bool) Status {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		status := indexer.Status()
		if condition(status) {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out, status = %+v", indexer.Status())
	return Status{}
}

func terminal(status Status) bool {
	return status.State != Starting && status.State != Indexing && status.State != Idle
}

func (fixture *fixture) start(t *testing.T, force bool) {
	t.Helper()
	if err := fixture.indexer.Start(t.Context(), []string{fixture.path}, force); err != nil {
		t.Fatal(err)
	}
}

func TestHappyPathProgressAndLocalCodebases(t *testing.T) {
	fixture := newFixture(t, "happy")
	if fixture.indexer.Status().State != Idle {
		t.Fatal("initial state is not idle")
	}
	fixture.start(t, false)
	first := waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing && status.Percent == 10 })
	second := waitStatus(t, fixture.indexer, func(status Status) bool { return status.Percent == 45 })
	status := waitStatus(t, fixture.indexer, terminal)
	if first.Percent >= second.Percent || status.State != Done || status.Percent != 100 || status.Files != 9 || status.Chunks != 24 {
		t.Fatalf("unexpected progress or result: %+v", status)
	}
	if status.StartedAt == nil || status.FinishedAt == nil || !status.FinishedAt.After(*status.StartedAt) || status.Path != fixture.path {
		t.Fatal("missing job identity or timestamps")
	}
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || rows[0].Path != fixture.path || rows[0].Chunks != 24 || rows[0].Files != 9 || !rows[0].Exists || rows[0].LastUpdated != "complete" {
		t.Fatalf("local rows = %+v", rows)
	}
	if _, err := os.Stat(fixture.snapshot + ".status-called"); !os.IsNotExist(err) {
		t.Fatal("normal progress must not be parsed from get_indexing_status")
	}
}

func TestFailuresAndSecretRedaction(t *testing.T) {
	for _, scenario := range []string{"tool_error", "error_text", "rpc_error", "snapshot_failed", "exit"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newFixture(t, scenario)
			fixture.start(t, false)
			status := waitStatus(t, fixture.indexer, terminal)
			if status.State != Failed || status.Message == "" || status.FinishedAt == nil {
				t.Fatalf("status = %+v", status)
			}
			fixture.mu.Lock()
			logs := strings.Join(fixture.logs, "\n")
			fixture.mu.Unlock()
			data, _ := json.Marshal(status)
			if strings.Contains(string(data)+logs, fixture.settings.Milvus.Password) {
				t.Fatal("credentials escaped in status or logs")
			}
			if scenario == "snapshot_failed" {
				if _, err := os.Stat(fixture.snapshot + ".status-called"); err != nil {
					t.Fatal("missing failure diagnostic request")
				}
			}
		})
	}
}

func TestCheckReadyWithExternalEmbedding(t *testing.T) {
	tests := []struct {
		name, baseURL string
		ready         Readiness
		wantError     bool
	}{
		{"local ready", "", Readiness{Online: true, Milvus: true, Embed: true}, false},
		{"local unavailable", "", Readiness{Online: true, Milvus: true}, true},
		{"whitespace is local", " \t", Readiness{Online: true, Milvus: true}, true},
		{"external http", "http://127.0.0.1:11434/v1", Readiness{Online: true, Milvus: true}, false},
		{"external https", "https://embed.example/v1", Readiness{Online: true, Milvus: true}, false},
		{"external offline", "https://embed.example/v1", Readiness{Milvus: true}, true},
		{"external missing Milvus", "https://embed.example/v1", Readiness{Online: true}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			embedding := config.DefaultEmbedding()
			embedding.BaseURL = test.baseURL
			if err := checkReady(test.ready, embedding); (err != nil) != test.wantError {
				t.Fatalf("checkReady error = %v, want error %t", err, test.wantError)
			}
		})
	}
}

func TestEmbeddingAPIKeyRedactedFromIndexerStatusAndLogs(t *testing.T) {
	settings := config.DefaultClient()
	var logs []string
	indexer := New(Options{Settings: func() config.Client { return settings }, Log: func(line string) { logs = append(logs, line) }})
	t.Cleanup(indexer.Close)
	indexer.remember(settings)
	settings.Embedding.APIKey = "custom-embedding-api-key"
	indexer.remember(settings)
	message := "embedding custom-embedding-api-key local-tei"
	indexer.status.Message, indexer.status.Details = message, []string{message}
	indexer.recent = []Result{{Message: message, Details: []string{message}}}
	indexer.events.Print(message)
	status := indexer.Status()
	for _, output := range []string{status.Message, strings.Join(status.Details, "\n"), status.Recent[0].Message, strings.Join(status.Recent[0].Details, "\n"), strings.Join(logs, "\n")} {
		if strings.Contains(output, settings.Embedding.APIKey) || !strings.Contains(output, "local-tei") || !strings.Contains(output, "[redacted]") {
			t.Fatal("indexer exposed a custom embedding key or redacted the public marker")
		}
	}
}

func TestUnavailableSnapshotsAreNotFailures(t *testing.T) {
	for _, scenario := range []string{"missing", "malformed", "v1"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newFixture(t, scenario)
			fixture.start(t, false)
			waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
			time.Sleep(60 * time.Millisecond)
			if status := fixture.indexer.Status(); status.State != Indexing || status.Percent != 0 {
				t.Fatalf("unavailable snapshot changed status: %+v", status)
			}
			if status := waitStatus(t, fixture.indexer, terminal); status.State != Done {
				t.Fatalf("snapshot recovery failed: %+v", status)
			}
		})
	}
}

func TestAlreadyIndexedAndForceReindex(t *testing.T) {
	fixture := newFixture(t, "already")
	fixture.start(t, false)
	if status := waitStatus(t, fixture.indexer, terminal); status.State != AlreadyIndexed || status.Percent != 100 || status.Chunks != 12 {
		t.Fatalf("already indexed = %+v", status)
	}
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		return fixtureCommand(environment, "force", fixture.snapshot, fixture.path)
	}
	fixture.start(t, true)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	time.Sleep(70 * time.Millisecond)
	if status := fixture.indexer.Status(); status.State != Indexing || status.Percent != 0 {
		t.Fatalf("stale indexed snapshot ended force job: %+v", status)
	}
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Done || status.Chunks != 24 {
		t.Fatalf("force result = %+v", status)
	}
}

func TestSecondStartRejectedAndCancelReapsProcess(t *testing.T) {
	fixture := newFixture(t, "tree")
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing && status.Percent > 0 })
	pids := fakePIDs(fixture.snapshot)
	if len(pids) != 2 {
		t.Fatalf("missing process tree: %v", pids)
	}
	if err := fixture.indexer.Start(t.Context(), []string{fixture.path}, true); !errors.Is(err, ErrRunning) {
		t.Fatalf("second start error = %v", err)
	}
	fixture.indexer.Cancel()
	if status := fixture.indexer.Status(); status.State != Canceled || status.FinishedAt == nil {
		t.Fatalf("cancel result = %+v", status)
	}
	assertProcessesGone(t, pids)
	fixture.indexer.Cancel()
}

func TestParentCancellationAndClose(t *testing.T) {
	fixture := newFixture(t, "hang")
	ctx, cancel := context.WithCancel(t.Context())
	if err := fixture.indexer.Start(ctx, []string{fixture.path}, false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	pids := fakePIDs(fixture.snapshot)
	cancel()
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Canceled {
		t.Fatalf("parent cancel = %+v", status)
	}
	assertProcessesGone(t, pids)
	fixture.indexer.Close()
	if fixture.indexer.Start(t.Context(), []string{fixture.path}, false) == nil {
		t.Fatal("closed indexer accepted new job")
	}
}

func TestPathChecksBeforeSpawn(t *testing.T) {
	fixture := newFixture(t, "happy")
	file := filepath.Join(filepath.Dir(fixture.path), "file.go")
	if err := os.WriteFile(file, []byte("package fake"), 0600); err != nil {
		t.Fatal(err)
	}
	drive := filepath.VolumeName(fixture.path) + string(filepath.Separator)
	paths := []string{"relative", "", filepath.Join(fixture.path, "missing"), file, drive, fixture.indexer.options.ProfilePath}
	spawned := false
	fixture.indexer.options.Command = func([]string) *exec.Cmd { spawned = true; return nil }
	for _, path := range paths {
		if err := fixture.indexer.Start(t.Context(), []string{path}, false); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
	if spawned {
		t.Fatal("path validation ran after spawn")
	}
	input := filepath.ToSlash(fixture.path) + "/nested/.."
	cleaned, err := cleanPath(input, fixture.indexer.options.ProfilePath)
	if err != nil || cleaned != fixture.path {
		t.Fatalf("path normalization = %q, %v", cleaned, err)
	}
}

func TestOfflineAndListenersRefusedBeforeSpawn(t *testing.T) {
	for _, ready := range []Readiness{{}, {Online: true}, {Online: true, Milvus: true}, {Online: true, Embed: true}} {
		fixture := newFixture(t, "happy")
		fixture.indexer.options.Ready = func() Readiness { return ready }
		fixture.indexer.options.Command = func([]string) *exec.Cmd { t.Fatal("spawned when not ready"); return nil }
		if err := fixture.indexer.Start(t.Context(), []string{fixture.path}, false); err == nil || !strings.ContainsAny(err.Error(), "\u8fde\u63a5\u7aef\u53e3") {
			t.Fatalf("readiness error = %v", err)
		}
	}
}

func TestMissingRuntimeAndCommandFailure(t *testing.T) {
	for _, missing := range []string{"node", "npx"} {
		fixture := newFixture(t, "happy")
		fixture.indexer.options.LookPath = func(name string) (string, error) {
			if name == missing {
				return "", exec.ErrNotFound
			}
			return name, nil
		}
		if err := fixture.indexer.Start(t.Context(), []string{fixture.path}, false); !errors.Is(err, mcpreg.ErrRuntimeNotFound) {
			t.Fatalf("runtime error = %v", err)
		}
	}
	fixture := newFixture(t, "happy")
	fixture.indexer.options.Command = func([]string) *exec.Cmd {
		return exec.Command(filepath.Join(fixture.path, "missing.exe"), fixture.settings.Milvus.Password)
	}
	fixture.start(t, false)
	status := waitStatus(t, fixture.indexer, terminal)
	if status.State != Failed || strings.Contains(status.Message, fixture.settings.Milvus.Password) {
		t.Fatal("unsafe command failure")
	}
}

func TestLocalCodebasesSortedAndMissingDirectories(t *testing.T) {
	fixture := newFixture(t, "happy")
	missing := filepath.Join(fixture.path, "z-missing")
	data, _ := json.Marshal(map[string]any{"formatVersion": "v2", "codebases": map[string]snapshotEntry{
		missing: {Status: "indexfailed", Files: -1}, fixture.path: {Status: "indexed", Files: 2, Chunks: 7, Updated: "2026-12-07T12:00:00Z"},
	}})
	if err := os.WriteFile(fixture.snapshot, data, 0600); err != nil {
		t.Fatal(err)
	}
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || rows[0].Path != fixture.path || !rows[0].Exists {
		t.Fatalf("rows = %+v", rows)
	}
	for _, content := range []string{"", "{", "{\"formatVersion\":\"v1\",\"indexedCodebases\":[\"ignored\"]}"} {
		os.WriteFile(fixture.snapshot, []byte(content), 0600)
		if !reflect.DeepEqual(fixture.indexer.LocalCodebases(), []LocalCodebase{}) {
			t.Fatal("invalid or v1 snapshot produced local entries")
		}
	}
}

func TestDefaultCommandUsesSharedEnvironmentWithoutSecretArguments(t *testing.T) {
	t.Setenv("ICONTEXT_INDEXER_PARENT", "fake-parent-value")
	settings := config.DefaultClient()
	settings.Milvus.Password = "fake-command-password"
	environment, err := mcpreg.Environment(settings)
	if err != nil {
		t.Fatal(err)
	}
	command := mcpCommand(environment, settings.Embedding.MCPPackage)
	want := []string{"cmd.exe", "/c", "npx", "-y", mcpreg.Package}
	if !reflect.DeepEqual(command.Args, want) || strings.Contains(strings.Join(command.Args, " "), settings.Milvus.Password) {
		t.Fatal("MCP command differs from registration or contains secret arguments")
	}
	joined := "\n" + strings.Join(command.Environ(), "\n") + "\n"
	if !strings.Contains(joined, "\nICONTEXT_INDEXER_PARENT=fake-parent-value\n") {
		t.Fatal("child lost parent environment")
	}
	for _, variable := range environment {
		if strings.HasPrefix(variable, "no_proxy=") {
			continue
		}
		if !strings.Contains(strings.ToLower(joined), "\n"+strings.ToLower(variable)+"\n") {
			t.Fatal("child lost a shared environment variable")
		}
	}
}

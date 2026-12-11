package indexer

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/mcpreg"
)

func TestIndexerEnvironmentDisablesSync(t *testing.T) {
	fixture := newFixture(t, "happy")
	environments := make(chan []string, 4)
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		environments <- append([]string{}, environment...)
		return fixtureCommand(environment, "happy", fixture.snapshot, fixture.path)
	}
	fixture.start(t, false)
	waitStatus(t, fixture.indexer, terminal)
	indexEnvironment := "\n" + strings.Join(<-environments, "\n") + "\n"
	for _, key := range []string{"CLAUDE_CONTEXT_BACKGROUND_SYNC", "CLAUDE_CONTEXT_TRIGGER_WATCHER"} {
		if !strings.Contains(indexEnvironment, "\n"+key+"=false\n") {
			t.Errorf("indexer did not disable %s", key)
		}
	}
	registration, err := mcpreg.Environment(fixture.settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(registration, "\n"), "CLAUDE_CONTEXT_") {
		t.Fatal("indexer switches leaked into registration")
	}
}

func TestFailedStderrLogAndTail(t *testing.T) {
	fixture := newFixture(t, "stderr_failed")
	path := filepath.Join(filepath.Dir(fixture.path), "data", "logs", "mcp-index.log")
	fixture.indexer.options.StderrLogPath = path
	fixture.start(t, false)
	status := waitStatus(t, fixture.indexer, terminal)
	fixture.indexer.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "phase=index path=") || !strings.Contains(text, "[mcp-index]") || !strings.Contains(text, "stderr-01 [redacted]") || !strings.Contains(text, "phase=clear_index") {
		t.Fatalf("missing job header, stderr, or cleanup header: %s", text)
	}
	if len(status.Details) != 30 || !strings.HasPrefix(status.Details[0], "stderr-16") || !strings.HasPrefix(status.Details[29], "stderr-45") || len(status.Recent) != 1 || len(status.Recent[0].Details) != 30 {
		t.Fatalf("failure tail = %+v", status)
	}
	fixture.mu.Lock()
	logs := strings.Join(fixture.logs, "\n")
	fixture.mu.Unlock()
	if !strings.Contains(logs, "Indexing end path=") || !strings.Contains(logs, "fixture failure [redacted]") {
		t.Fatal("client log lost failure diagnostics")
	}
	encoded, _ := json.Marshal(status)
	if strings.Contains(text+logs+string(encoded), fixture.settings.Milvus.Password) {
		t.Fatal("stderr or result leaked secret")
	}
	status.Details[0], status.Recent[0].Details[0] = "mutated", "mutated"
	if fixture.indexer.Status().Recent[0].Details[0] == "mutated" {
		t.Fatal("result leaked its diagnostic slice")
	}
}

func TestStderrRotatesAtLimitAndRedactsSplitWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-index.log")
	events := applog.NewRecorder(nil)
	events.Remember("fake-secret-value")
	capture := &diagnostics{path: path, events: events}
	data := []byte(strings.Repeat("x", applog.MaxSize-80))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	capture.Write([]byte("prefix fake-se"))
	capture.Write([]byte("cret-value suffix\n"))
	capture.Write([]byte(strings.Repeat("z", 200) + "\n"))
	capture.Close()
	old, err := os.ReadFile(path + ".1")
	if err != nil || !strings.Contains(string(old), "prefix [redacted] suffix") || len(old) > applog.MaxSize {
		t.Fatal("rotation did not preserve bounded redacted old log")
	}
	current, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(current), strings.Repeat("z", 200)) || len(current) > applog.MaxSize {
		t.Fatal("rotation lost latest stderr")
	}
	capture = &diagnostics{path: path, events: events}
	capture.Header(`D:\Work\project`, "index")
	capture.Close()
	appended, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(appended), string(current)) {
		t.Fatal("new process truncated log")
	}
	if err := os.WriteFile(path, make([]byte, applog.MaxSize), 0600); err != nil {
		t.Fatal(err)
	}
	capture = &diagnostics{path: path, events: events}
	capture.Write([]byte("second rotation\n"))
	capture.Close()
	old, _ = os.ReadFile(path + ".1")
	if len(old) != applog.MaxSize {
		t.Fatal("second rotation did not replace one old file")
	}
	if _, err := os.Stat(path + ".2"); !os.IsNotExist(err) {
		t.Fatal("rotation kept more than one old file")
	}
}

func TestPartialFailureAndCancellationClearIndex(t *testing.T) {
	for _, scenario := range []string{"snapshot_failed", "hang", "clear_reconcile"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newFixture(t, scenario)
			fixture.start(t, false)
			if scenario == "hang" {
				waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing && status.Percent > 0 })
				fixture.indexer.Cancel()
			}
			status := waitStatus(t, fixture.indexer, terminal)
			if status.State != Failed && status.State != Canceled {
				t.Fatalf("unexpected terminal state: %s", status.State)
			}
			if _, err := os.Stat(fixture.snapshot + ".clear-called"); err != nil {
				t.Fatal("partial index did not call clear_index")
			}
			if _, err := os.Stat(fixture.snapshot); !os.IsNotExist(err) {
				t.Fatal("successful cleanup left partial snapshot")
			}
			if len(fixture.indexer.LocalCodebases()) != 0 {
				t.Fatal("cleared path still shows local index")
			}
		})
	}
}

func TestFailedClearPersistsIncompleteAndForcesRetry(t *testing.T) {
	for _, scenario := range []string{"clear_failed", "clear_hang"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newFixture(t, scenario)
			fixture.indexer.options.CleanupTimeout = 100 * time.Millisecond
			saved := make(chan indexHistory, 4)
			fixture.indexer.options.SaveIndexState = func(path string, completion *config.IndexCompletion, incomplete bool) error {
				saved <- indexHistory{path: path, completion: completion, incomplete: incomplete}
				return nil
			}
			fixture.start(t, false)
			status := waitStatus(t, fixture.indexer, terminal)
			if status.State != Failed || len(saved) != 1 || !(<-saved).incomplete {
				t.Fatal("failed clear did not persist incomplete path")
			}
			rows := fixture.indexer.LocalCodebases()
			if len(rows) != 1 || !rows[0].Incomplete || rows[0].Status != "incomplete" || rows[0].CompletedHere {
				t.Fatalf("incomplete row = %+v", rows)
			}
			writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 64, Chunks: 64, Updated: "recovered"})
			fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
				return fixtureCommand(environment, "force", fixture.snapshot, fixture.path)
			}
			fixture.start(t, false)
			status = waitStatus(t, fixture.indexer, terminal)
			if status.State != Done || len(saved) != 1 {
				t.Fatalf("incomplete retry was skipped: %+v", status)
			}
			record := <-saved
			if record.incomplete || record.completion == nil || record.completion.Path != fixture.path || record.completion.Files != 9 || record.completion.Chunks != 24 || record.completion.FinishedAt.IsZero() {
				t.Fatalf("completion record = %+v", record)
			}
			rows = fixture.indexer.LocalCodebases()
			if len(rows) != 1 || rows[0].Incomplete || !rows[0].CompletedHere || rows[0].CompletedAt == "" || rows[0].Recovered {
				t.Fatalf("done row = %+v", rows)
			}
		})
	}
}

func TestPersistedHistoryOverridesRecoveredSnapshot(t *testing.T) {
	fixture := newFixture(t, "force")
	fixture.settings.IncompleteIndexes = []string{strings.ToUpper(fixture.path) + string(filepath.Separator)}
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 64, Chunks: 64})
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || !rows[0].Incomplete || rows[0].Recovered {
		t.Fatal("incomplete persistence lost to database recovery")
	}
	fixture.start(t, false)
	if status := waitStatus(t, fixture.indexer, terminal); status.State != Done {
		t.Fatalf("persisted incomplete path did not force: %+v", status)
	}
}

func TestRecoveredAndCompletedHereAreDistinct(t *testing.T) {
	fixture := newFixture(t, "happy")
	writeFakeSnapshot(fixture.snapshot, fixture.path, snapshotEntry{Status: "indexed", Files: 64, Chunks: 64})
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || !rows[0].Recovered || rows[0].CompletedHere {
		t.Fatalf("recovered row = %+v", rows)
	}
	fixture.settings.CompletedIndexes = []config.IndexCompletion{{Path: strings.ToUpper(fixture.path), Files: 64, Chunks: 64, FinishedAt: time.Now()}}
	rows = fixture.indexer.LocalCodebases()
	if len(rows) != 1 || rows[0].Recovered || !rows[0].CompletedHere {
		t.Fatalf("completed row = %+v", rows)
	}
}

func TestStaleInterruptMarkAfterCompletionStaysIndexed(t *testing.T) {
	fixture := newFixture(t, "happy")
	finished := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	fixture.settings.CompletedIndexes = []config.IndexCompletion{{Path: fixture.path, Files: 120, Chunks: 900, FinishedAt: finished}}
	mark := snapshotEntry{Status: "indexfailed", ErrorMessage: "Indexing was interrupted (MCP server restarted)"}
	mark.Updated = finished.Add(-time.Minute).Format("2006-01-02T15:04:05.000Z")
	writeFakeSnapshot(fixture.snapshot, fixture.path, mark)
	rows := fixture.indexer.LocalCodebases()
	if len(rows) != 1 || rows[0].Status != "indexed" || rows[0].Chunks != 900 || !rows[0].CompletedHere || rows[0].Recovered {
		t.Fatalf("stale mark from another process hid a finished index: %+v", rows)
	}
	mark.Updated = finished.Add(time.Minute).Format("2006-01-02T15:04:05.000Z")
	writeFakeSnapshot(fixture.snapshot, fixture.path, mark)
	if rows = fixture.indexer.LocalCodebases(); len(rows) != 1 || rows[0].Status != "indexfailed" {
		t.Fatalf("interruption after completion must stay failed: %+v", rows)
	}
	mark.ErrorMessage = "UNAVAILABLE: No connection established"
	mark.Updated = finished.Add(-time.Minute).Format("2006-01-02T15:04:05.000Z")
	writeFakeSnapshot(fixture.snapshot, fixture.path, mark)
	if rows = fixture.indexer.LocalCodebases(); len(rows) != 1 || rows[0].Status != "indexfailed" {
		t.Fatalf("other failures must stay failed: %+v", rows)
	}
}

func TestQueueContinuesAfterFailureAndReapsEveryProcess(t *testing.T) {
	fixture, paths, _ := queueFixture(t, "tree_failed")
	var order []string
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		assertProcessesGone(t, fakePIDs(fixture.snapshot))
		path := fixture.indexer.Status().Path
		scenario := "happy"
		if path == paths[0] {
			scenario = "tree_failed"
		}
		if len(order) == 0 || order[len(order)-1] != path {
			order = append(order, path)
		}
		return fixtureCommand(environment, scenario, fixture.snapshot, path)
	}
	if err := fixture.indexer.Start(t.Context(), paths, false); err != nil {
		t.Fatal(err)
	}
	status := waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 3 && terminal(status) })
	if fmt.Sprint(order) != fmt.Sprint(paths) || status.Recent[0].State != Failed || status.Recent[1].State != Done || status.Recent[2].State != Done {
		t.Fatalf("failure contaminated queue: order=%v status=%+v", order, status)
	}
	fixture.mu.Lock()
	logs := strings.Join(fixture.logs, "\n")
	fixture.mu.Unlock()
	if strings.Count(logs, "Indexing start path=") != 3 || strings.Count(logs, "Indexing end path=") != 3 || !strings.Contains(logs, "duration=") || !strings.Contains(logs, "chunks=24") {
		t.Fatal("missing job lifecycle logging")
	}
}

func TestQueuedJobUsesCurrentListenerPorts(t *testing.T) {
	fixture, paths, _ := queueFixture(t, "hang")
	var settingsMu sync.Mutex
	settings := config.CloneClient(fixture.settings)
	fixture.indexer.options.Settings = func() config.Client {
		settingsMu.Lock()
		defer settingsMu.Unlock()
		return config.CloneClient(settings)
	}
	environments := make(chan []string, 4)
	command := fixture.indexer.options.Command
	fixture.indexer.options.Command = func(environment []string) *exec.Cmd {
		if fixture.indexer.Status().Path == paths[1] {
			environments <- append([]string{}, environment...)
		}
		return command(environment)
	}
	if err := fixture.indexer.Start(t.Context(), paths[:2], false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, fixture.indexer, func(status Status) bool { return status.State == Indexing })
	settingsMu.Lock()
	settings.Listeners["embed"] = config.Listener{Port: 18081, Enabled: true}
	settingsMu.Unlock()
	fixture.indexer.Cancel()
	waitStatus(t, fixture.indexer, func(status Status) bool { return len(status.Recent) == 2 && terminal(status) })
	if len(environments) != 1 {
		t.Fatal("queued job did not start once")
	}
	if !strings.Contains("\n"+strings.Join(<-environments, "\n")+"\n", "\nOPENAI_BASE_URL=http://127.0.0.1:18081/v1\n") {
		t.Fatal("queued job used stale listener settings")
	}
}

package clientapp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/config"
)

func TestAutoRepairFailurePersistsAndCompletionClearsIt(t *testing.T) {
	app, err := Open(t.TempDir(), Options{Protector: folderProtector{}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(app.dataDir, "project")
	completion := &config.IndexCompletion{Files: 5, Chunks: 17, FinishedAt: time.Now()}
	if err := app.UpdateIndexState(path, completion, false); err != nil {
		t.Fatal(err)
	}
	failure := config.AutoRepairFailure{Path: path, RetryAfter: time.Now().UTC().Add(24 * time.Hour), LastError: "fake error"}
	if err := app.UpdateAutoRepairFailure(failure); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadClient(app.dataDir, folderProtector{})
	if err != nil || len(loaded.AutoRepairFailures) != 1 || loaded.AutoRepairFailures[0] != failure || len(loaded.IncompleteIndexes) != 1 || len(loaded.CompletedIndexes) != 0 {
		t.Fatalf("failure persistence = %+v, %v", loaded.AutoRepairFailures, err)
	}
	stale := app.Settings()
	stale.AutoRepairFailures[0].LastError = "stale"
	stale.AutoRepairEnabled = false
	if err := app.UpdateSettings(stale); err != nil {
		t.Fatal(err)
	}
	if app.Settings().AutoRepairFailures[0].LastError != failure.LastError {
		t.Fatal("settings save overwrote owned cooldown")
	}
	failure.Path, failure.LastError = strings.ToUpper(path), "replacement"
	if err := app.UpdateAutoRepairFailure(failure); err != nil {
		t.Fatal(err)
	}
	if len(app.Settings().AutoRepairFailures) != 1 {
		t.Fatal("duplicate cooldown for same path")
	}
	if err := app.UpdateIndexState(path, completion, false); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.LoadClient(app.dataDir, folderProtector{})
	if err != nil || len(loaded.AutoRepairFailures) != 0 || len(loaded.IncompleteIndexes) != 0 || len(loaded.CompletedIndexes) != 1 || loaded.AutoRepairEnabled {
		t.Fatalf("completion failed to clear repair history: %+v, %v", loaded.AutoRepairFailures, err)
	}
}

package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"icontext/internal/config"
)

func TestAutoRepairDefaultsAndExplicitOptOut(t *testing.T) {
	for _, value := range []string{"{}", `{"auto_repair_enabled":false}`, `{"auto_repair_enabled":true}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "client.json"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		settings, err := config.LoadClient(dir, fakeProtector{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.AutoRepairEnabled != (value != `{"auto_repair_enabled":false}`) {
			t.Fatalf("auto repair default/opt-out lost: %+v", settings)
		}
	}
	if !config.DefaultClient().AutoRepairEnabled {
		t.Fatal("auto repair must default on")
	}
}

func TestAutoRepairFailuresRoundTripAndClone(t *testing.T) {
	dir := t.TempDir()
	settings := config.DefaultClient()
	settings.AutoRepairEnabled = false
	failure := config.AutoRepairFailure{Path: filepath.Join(dir, "project"), RetryAfter: time.Now().UTC().Add(24 * time.Hour), LastError: "fake index error"}
	settings.AutoRepairFailures = []config.AutoRepairFailure{failure}
	if err := config.SaveClient(dir, settings, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadClient(dir, fakeProtector{})
	if err != nil || loaded.AutoRepairEnabled || len(loaded.AutoRepairFailures) != 1 || loaded.AutoRepairFailures[0] != failure {
		t.Fatalf("repair policy round trip: %+v, %v", loaded.AutoRepairFailures, err)
	}
	copy := config.CloneClient(loaded)
	copy.AutoRepairFailures[0].LastError = "mutated"
	if loaded.AutoRepairFailures[0].LastError != failure.LastError {
		t.Fatal("clone leaked failures slice")
	}
}

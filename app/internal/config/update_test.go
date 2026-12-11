package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"icontext/internal/config"
)

func TestAutoUpdateDefaultsAndExplicitOptOut(t *testing.T) {
	for _, value := range []string{"{}", `{"auto_update":false}`, `{"auto_update":true}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "client.json"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		settings, err := config.LoadClient(dir, fakeProtector{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.AutoUpdate != (value != `{"auto_update":false}`) {
			t.Fatalf("auto update default/opt-out lost: %+v", settings)
		}
	}
	if !config.DefaultClient().AutoUpdate {
		t.Fatal("auto update must default on")
	}
}

func TestUpdateResultsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	settings := config.DefaultClient()
	settings.AutoUpdate = false
	settings.FailedUpdateBuild, settings.FailedUpdateError = "20261208.010203", "fake health timeout"
	settings.UpdatedBuildID = "20261207.010203"
	if err := config.SaveClient(dir, settings, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadClient(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AutoUpdate || loaded.FailedUpdateBuild != settings.FailedUpdateBuild || loaded.FailedUpdateError != settings.FailedUpdateError || loaded.UpdatedBuildID != settings.UpdatedBuildID {
		t.Fatalf("update result persistence lost: %+v", loaded)
	}
}

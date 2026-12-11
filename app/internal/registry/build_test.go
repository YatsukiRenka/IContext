package registry_test

import (
	"errors"
	"testing"

	"icontext/internal/registry"
)

func TestBuildReportPersistsWithoutChangingAuthorization(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	fp := fingerprint("paired")
	if _, err := store.Add("Laptop", fp); err != nil {
		t.Fatal(err)
	}
	store.SetChangeListener(func(string) { t.Error("build report changed authorization") })
	if err := store.ReportBuild(fp, "20261208.010203"); err != nil {
		t.Fatal(err)
	}
	reloaded, found := openRegistry(t, dir).Lookup(fp)
	if !found || reloaded.BuildID != "20261208.010203" || !reloaded.Enabled {
		t.Fatalf("persisted report = %+v", reloaded)
	}
	if err := store.ReportBuild(fp, "arbitrary build"); err == nil {
		t.Fatal("invalid build report accepted")
	}
	unchanged, _ := store.Lookup(fp)
	if unchanged != reloaded {
		t.Fatal("invalid report changed registry")
	}
	if err := store.ReportBuild(fingerprint("unpaired"), "20261208.010203"); !errors.Is(err, registry.ErrNotFound) {
		t.Fatalf("unknown client build report = %v", err)
	}
	if err := store.ReportBuild(fp, ""); err != nil {
		t.Fatal(err)
	}
	unknown, _ := openRegistry(t, dir).Lookup(fp)
	if unknown.BuildID != "" || !unknown.Enabled {
		t.Fatal("unknown build was not persisted or changed authorization")
	}
}

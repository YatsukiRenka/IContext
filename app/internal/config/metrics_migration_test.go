package config_test

import (
	"bytes"
	"maps"
	"path/filepath"
	"reflect"
	"testing"

	"icontext/internal/config"
)

func TestLoadServerAddsPrometheusWithoutChangingOtherTargets(t *testing.T) {
	for _, item := range []struct {
		name    string
		targets map[string]string
	}{
		{"legacy", map[string]string{"milvus": "127.0.0.1:29530", "embed": "127.0.0.1:8181", "custom": "127.0.0.1:12345"}},
		{"empty", map[string]string{}},
		{"null", nil},
		{"configured", map[string]string{"prometheus": "127.0.0.1:19090", "custom": "127.0.0.1:12345"}},
	} {
		t.Run(item.name, func(t *testing.T) { testPrometheusMigration(t, item.targets) })
	}
}

func testPrometheusMigration(t *testing.T, targets map[string]string) {
	t.Helper()
	dir := t.TempDir()
	want := serverFixture(t)
	want.Targets = maps.Clone(targets)
	if err := config.SaveServer(dir, want, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.json")
	before := readFile(t, path)
	if want.Targets == nil {
		want.Targets = make(map[string]string)
	}
	if _, exists := want.Targets["prometheus"]; !exists {
		want.Targets["prometheus"] = "127.0.0.1:9090"
	}
	loaded, err := config.LoadServer(dir, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, want) {
		t.Fatal("migration changed existing settings or lost the Prometheus target")
	}
	if !bytes.Equal(before, readFile(t, path)) {
		t.Fatal("loading config unexpectedly rewrote the file")
	}
	if err := config.SaveServer(dir, loaded, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	again, err := config.LoadServer(dir, fakeProtector{})
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Fatalf("migration is not stable across save/load: %v", err)
	}
}

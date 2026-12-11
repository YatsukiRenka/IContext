package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"icontext/internal/config"
)

func TestThemeStorePreservesOpaqueFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	before := map[string]json.RawMessage{
		"secrets": json.RawMessage(`{"relay_token":"fake-opaque-ciphertext"}`),
		"targets": json.RawMessage(`{"milvus":"127.0.0.1:19530"}`),
		"future":  json.RawMessage(`{"enabled":true}`),
	}
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	store := config.NewServerThemeStore(dir)
	if err := store.SetTheme(config.ThemeDark); err != nil {
		t.Fatal(err)
	}
	afterData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var after map[string]json.RawMessage
	if err := json.Unmarshal(afterData, &after); err != nil {
		t.Fatal(err)
	}
	for name, value := range before {
		var compactBefore, compactAfter any
		if err := json.Unmarshal(value, &compactBefore); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(after[name], &compactAfter); err != nil {
			t.Fatal(err)
		}
		left, _ := json.Marshal(compactBefore)
		right, _ := json.Marshal(compactAfter)
		if string(left) != string(right) {
			t.Fatalf("theme write changed %s", name)
		}
	}
	if theme, err := store.GetTheme(); err != nil || theme != config.ThemeDark {
		t.Fatalf("theme = %q, error = %v", theme, err)
	}
}

func TestCoreSavesPreserveNewerTheme(t *testing.T) {
	dir := t.TempDir()
	server, client := config.DefaultServer(), config.DefaultClient()
	if err := config.SaveServer(dir, server, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveClient(dir, client, fakeProtector{}); err != nil {
		t.Fatal(err)
	}
	for _, store := range []*config.ThemeStore{config.NewServerThemeStore(dir), config.NewClientThemeStore(dir)} {
		if err := store.SetTheme(config.ThemeDark); err != nil {
			t.Fatal(err)
		}
	}
	server.GatewayPort++
	client.VisitorPort++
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
	if loadedServer.Theme != config.ThemeDark || loadedClient.Theme != config.ThemeDark {
		t.Fatal("stale core settings overwrote the newer theme")
	}
	if loadedServer.GatewayPort != server.GatewayPort || loadedClient.VisitorPort != client.VisitorPort {
		t.Fatal("theme preservation discarded unrelated settings")
	}
}

func TestThemeDefaultsAndInvalidValues(t *testing.T) {
	dir := t.TempDir()
	store := config.NewClientThemeStore(dir)
	if theme, err := store.GetTheme(); err != nil || theme != config.ThemeSystem {
		t.Fatalf("missing theme = %q, error = %v", theme, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "client.json")); !os.IsNotExist(err) {
		t.Fatal("reading default theme created a config file")
	}
	if err := store.SetTheme(config.Theme("invalid")); err == nil {
		t.Fatal("invalid theme was accepted")
	}
	if err := store.SetTheme(config.ThemeLight); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadClient(dir, fakeProtector{})
	if err != nil || loaded.Theme != config.ThemeLight || loaded.VisitorPort != 27210 {
		t.Fatalf("theme-only config lost defaults: %v, %v", loaded, err)
	}
}

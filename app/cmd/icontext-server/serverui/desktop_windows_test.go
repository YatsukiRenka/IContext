package serverui

import (
	"os"
	"path/filepath"
	"testing"

	"icontext/internal/winutil"
)

type fakeRunKey struct{ value string }

func (key *fakeRunKey) Get(string) (string, error) { return key.value, nil }
func (key *fakeRunKey) Set(_ string, value string) error {
	key.value = value
	return nil
}
func (key *fakeRunKey) Delete(string) error { key.value = ""; return nil }

func TestNativeAutostartAdapterUsesFakeRunKey(t *testing.T) {
	key := &fakeRunKey{}
	autostart, err := winutil.NewAutostart(appName, key)
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "icontext-server.exe")
	desktop := &nativeDesktop{executable: executable, autostart: autostart}
	if err := desktop.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	if enabled, err := desktop.AutostartEnabled(); err != nil || !enabled || key.value != `"`+executable+`" -minimized` {
		t.Fatal("autostart registration lost quoted path or minimized flag")
	}
	if err := desktop.SetAutostart(false); err != nil {
		t.Fatal(err)
	}
	if enabled, err := desktop.AutostartEnabled(); err != nil || enabled {
		t.Fatal("autostart registration not removed")
	}
}

func TestNativePairingWriterWritesOnlyChosenPath(t *testing.T) {
	desktop := &nativeDesktop{}
	path := filepath.Join(t.TempDir(), "laptop.icontext-pair")
	if err := desktop.WritePairing(path, []byte("fake-pairing-file")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "fake-pairing-file" {
		t.Fatalf("pairing file contents: %q, %v", data, err)
	}
}

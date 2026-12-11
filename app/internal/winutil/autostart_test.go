package winutil

import (
	"errors"
	"testing"
)

type fakeRunKey struct {
	values    map[string]string
	getErr    error
	setErr    error
	deleteErr error
}

func (f *fakeRunKey) Get(name string) (string, error) {
	return f.values[name], f.getErr
}

func (f *fakeRunKey) Set(name, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.values[name] = value
	return nil
}

func (f *fakeRunKey) Delete(name string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.values, name)
	return nil
}

func TestAutostartLifecycleAndAppIsolation(t *testing.T) {
	key := &fakeRunKey{values: make(map[string]string)}
	server := newTestAutostart(t, "IContext Server", key)
	client := newTestAutostart(t, "IContext Client", key)
	if command, err := server.Get(); err != nil || command != "" {
		t.Fatalf("initial command = %q, error = %v", command, err)
	}
	if err := server.Enable(`C:\Portable Apps\IContext\icontext-server.exe`); err != nil {
		t.Fatal(err)
	}
	if err := client.Enable(`C:\IContext\icontext-client.exe`); err != nil {
		t.Fatal(err)
	}
	command, err := server.Get()
	if err != nil || command != `"C:\Portable Apps\IContext\icontext-server.exe" -minimized` {
		t.Fatalf("server command = %q, error = %v", command, err)
	}
	if err := server.Disable(); err != nil {
		t.Fatal(err)
	}
	if err := server.Disable(); err != nil {
		t.Fatalf("disable must be idempotent: %v", err)
	}
	if command, err := server.Get(); err != nil || command != "" {
		t.Fatalf("disabled command = %q, error = %v", command, err)
	}
	if command, err := client.Get(); err != nil || command != `"C:\IContext\icontext-client.exe" -minimized` {
		t.Fatalf("client command = %q, error = %v", command, err)
	}
}

func TestAutostartRejectsInvalidPathsWithoutChangingRegistry(t *testing.T) {
	key := &fakeRunKey{values: map[string]string{"IContext Test": "unchanged"}}
	autostart := newTestAutostart(t, "IContext Test", key)
	paths := []string{"", "relative.exe", `C:relative.exe`, `C:\bad"path.exe`, "C:\\bad\npath.exe", `C:\folder\`, `C:\app.exe -other`}
	for _, path := range paths {
		if err := autostart.Enable(path); err == nil {
			t.Fatalf("invalid executable accepted: %q", path)
		}
	}
	if key.values["IContext Test"] != "unchanged" {
		t.Fatal("invalid path changed the registry value")
	}
}

func TestAutostartPropagatesRegistryErrors(t *testing.T) {
	failure := errors.New("fake registry failure")
	key := &fakeRunKey{getErr: failure, setErr: failure, deleteErr: failure}
	autostart := newTestAutostart(t, "IContext Test", key)
	_, getErr := autostart.Get()
	for _, err := range []error{getErr, autostart.Enable(`C:\app.exe`), autostart.Disable()} {
		if !errors.Is(err, failure) {
			t.Fatalf("registry error not preserved: %v", err)
		}
	}
}

func TestAutostartRequiresNameAndRegistry(t *testing.T) {
	key := &fakeRunKey{}
	for _, name := range []string{"", " ", "bad\x00name", "bad\nname"} {
		if _, err := NewAutostart(name, key); err == nil {
			t.Fatalf("invalid name accepted: %q", name)
		}
	}
	if _, err := NewAutostart("IContext Test", nil); err == nil {
		t.Fatal("nil registry accepted")
	}
}

func newTestAutostart(t *testing.T, name string, key RunKey) *Autostart {
	t.Helper()
	autostart, err := NewAutostart(name, key)
	if err != nil {
		t.Fatal(err)
	}
	return autostart
}

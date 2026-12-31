package registry_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/registry"
)

func TestAddAndLookup(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	client, err := store.Add("Laptop_1", fingerprint("laptop"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := store.Lookup(client.Fingerprint)
	if !ok || got != client || !client.Enabled || client.Created.IsZero() || !client.LastSeen.IsZero() {
		t.Fatalf("incorrect client entry: %+v", got)
	}
	if !store.IsAllowed(client.Fingerprint) || store.IsAllowed(fingerprint("unknown")) {
		t.Fatal("incorrect authorization result")
	}
	got.Enabled = false
	list := store.List()
	list[0].Name = "changed"
	unchanged, _ := store.Lookup(client.Fingerprint)
	if unchanged != client {
		t.Fatal("returned values can mutate registry state")
	}
	if len(readFile(t, filepath.Join(dir, "clients.json"))) == 0 {
		t.Fatal("client entry was not persisted")
	}
}

func TestDuplicateNamesAndFingerprintsRejected(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	if _, err := store.Add("Laptop", fingerprint("first")); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, filepath.Join(dir, "clients.json"))
	for _, name := range []string{"Laptop", "laptop", "LAPTOP", "LaPtOp"} {
		if _, err := store.Add(name, fingerprint(name)); !errors.Is(err, registry.ErrDuplicateName) {
			t.Fatalf("duplicate name %q: %v", name, err)
		}
	}
	if _, err := store.Add("Other", fingerprint("first")); !errors.Is(err, registry.ErrDuplicateFingerprint) {
		t.Fatalf("duplicate fingerprint: %v", err)
	}
	if len(store.List()) != 1 || !bytes.Equal(readFile(t, filepath.Join(dir, "clients.json")), before) {
		t.Fatal("duplicate add changed registry")
	}
}

func TestInvalidNamesRejected(t *testing.T) {
	store := openRegistry(t, t.TempDir())
	invalid := []string{"", strings.Repeat("a", 33), "has space", "dot.name", "slash/name", "back\\name", "line\n", "\u4e2d", "name\x00"}
	for _, name := range invalid {
		if _, err := store.Add(name, fingerprint(name)); err == nil {
			t.Fatalf("invalid name %q accepted", name)
		}
	}
	if len(store.List()) != 0 {
		t.Fatal("invalid names changed registry")
	}
	for _, name := range []string{"A", "_", "a-Z_09", strings.Repeat("a", 32)} {
		if _, err := store.Add(name, fingerprint(name)); err != nil {
			t.Fatalf("valid name %q rejected: %v", name, err)
		}
	}
}

func TestInvalidFingerprintsRejected(t *testing.T) {
	store := openRegistry(t, t.TempDir())
	for _, value := range []string{"", "1234", strings.Repeat("g", 64), strings.ToUpper(fingerprint("test"))} {
		if _, err := store.Add("Laptop", value); err == nil {
			t.Fatalf("invalid fingerprint %q accepted", value)
		}
	}
}

func TestDisableEnableRemoveAndReentrantListener(t *testing.T) {
	store := openRegistry(t, t.TempDir())
	fp := fingerprint("paired")
	if _, err := store.Add("Laptop", fp); err != nil {
		t.Fatal(err)
	}
	type event struct {
		fingerprint string
		allowed     bool
		found       bool
	}
	events := make(chan event, 4)
	store.SetChangeListener(func(changed string) {
		_, found := store.Lookup(changed)
		events <- event{changed, store.IsAllowed(changed), found}
	})
	runMutation(t, func() error { return store.Disable(fp) })
	if got := <-events; got != (event{fp, false, true}) || store.IsAllowed(fp) {
		t.Fatalf("disable event = %+v", got)
	}
	runMutation(t, func() error { return store.Enable(fp) })
	if got := <-events; got != (event{fp, true, true}) || !store.IsAllowed(fp) {
		t.Fatalf("enable event = %+v", got)
	}
	runMutation(t, func() error { return store.Enable(fp) })
	runMutation(t, func() error { return store.TouchLastSeen(fp, time.Now().UTC()) })
	if len(events) != 0 {
		t.Fatal("no-op enable or last-seen update notified authorization listener")
	}
	runMutation(t, func() error { return store.Remove(fp) })
	if got := <-events; got != (event{fp, false, false}) || store.IsAllowed(fp) {
		t.Fatalf("remove event = %+v", got)
	}
}

func TestPersistenceAndTouchLastSeen(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	alpha, err := store.Add("Alpha", fingerprint("alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add("beta", fingerprint("beta")); err != nil {
		t.Fatal(err)
	}
	if err := store.Disable(alpha.Fingerprint); err != nil {
		t.Fatal(err)
	}
	seen := alpha.Created.Add(time.Minute)
	if err := store.TouchLastSeen(alpha.Fingerprint, seen); err != nil {
		t.Fatal(err)
	}
	if err := store.TouchLastSeen(alpha.Fingerprint, seen.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	inMemory, ok := store.Lookup(alpha.Fingerprint)
	if !ok || inMemory.Enabled || !inMemory.LastSeen.Equal(seen) {
		t.Fatalf("in-memory last seen missing: %+v", inMemory)
	}
	beforeFlush, ok := openRegistry(t, dir).Lookup(alpha.Fingerprint)
	if !ok || beforeFlush.Enabled || !beforeFlush.LastSeen.IsZero() {
		t.Fatalf("last seen persisted before flush: %+v", beforeFlush)
	}
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	reloaded := openRegistry(t, dir)
	got, ok := reloaded.Lookup(alpha.Fingerprint)
	if !ok || got.Enabled || !got.Created.Equal(alpha.Created) || !got.LastSeen.Equal(seen) {
		t.Fatalf("reload changed entry: %+v", got)
	}
	if !reflect.DeepEqual(store.List(), reloaded.List()) {
		t.Fatal("reload changed client list")
	}
	for _, client := range reloaded.List() {
		if err := reloaded.Remove(client.Fingerprint); err != nil {
			t.Fatal(err)
		}
	}
	if len(openRegistry(t, dir).List()) != 0 {
		t.Fatal("removed clients reappeared after reload")
	}
}

func TestMissingClientOperations(t *testing.T) {
	store := openRegistry(t, t.TempDir())
	fp := fingerprint("missing")
	operations := []func() error{
		func() error { return store.Disable(fp) },
		func() error { return store.Enable(fp) },
		func() error { return store.Remove(fp) },
		func() error { return store.TouchLastSeen(fp, time.Now()) },
	}
	for _, operation := range operations {
		if err := operation(); !errors.Is(err, registry.ErrNotFound) {
			t.Fatalf("missing client error = %v", err)
		}
	}
}

func TestFailedPersistenceDoesNotPublishChanges(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	fp := fingerprint("paired")
	if _, err := store.Add("Laptop", fp); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clients.json")
	before := readFile(t, path)
	if err := os.Rename(path, path+".backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	notified := false
	store.SetChangeListener(func(string) { notified = true })
	if err := store.Disable(fp); err == nil {
		t.Fatal("disable succeeded despite failed persistence")
	}
	if _, err := store.Add("Other", fingerprint("other")); err == nil {
		t.Fatal("add succeeded despite failed persistence")
	}
	if !store.IsAllowed(fp) || len(store.List()) != 1 || notified {
		t.Fatal("failed persistence changed in-memory state or notified listener")
	}
	if !bytes.Equal(readFile(t, path+".backup"), before) {
		t.Fatal("failed persistence changed original bytes")
	}
	files, err := filepath.Glob(filepath.Join(dir, ".*.tmp"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}

func TestConcurrentIsAllowedAndAdd(t *testing.T) {
	dir := t.TempDir()
	store := openRegistry(t, dir)
	stable := fingerprint("stable")
	if _, err := store.Add("Stable", stable); err != nil {
		t.Fatal(err)
	}
	const writers, readers = 32, 4
	errors := make(chan error, writers+readers)
	stop := make(chan struct{})
	var reading, writing sync.WaitGroup
	for range readers {
		reading.Go(func() {
			readUntilStopped(store, stable, stop, errors)
		})
	}
	for index := range writers {
		writing.Go(func() {
			name := fmt.Sprintf("Client_%02d", index)
			_, err := store.Add(name, fingerprint(name))
			if err != nil {
				errors <- err
			}
		})
	}
	writing.Wait()
	close(stop)
	reading.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	if len(store.List()) != writers+1 || len(openRegistry(t, dir).List()) != writers+1 {
		t.Fatal("concurrent additions were lost")
	}
}

func readUntilStopped(store *registry.Registry, stable string, stop <-chan struct{}, failures chan<- error) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		if !store.IsAllowed(stable) {
			failures <- errors.New("existing client lost authorization during add")
			return
		}
		runtime.Gosched()
	}
}

func openRegistry(t *testing.T, dir string) *registry.Registry {
	t.Helper()
	store, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func runMutation(t *testing.T, operation func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- operation() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("mutation or reentrant listener blocked")
	}
}

func fingerprint(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadsAndTouchDoNotWaitForBlockedWrite(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	store.write = func(path string, clients map[string]Client) error {
		close(entered)
		<-release
		return writeClients(path, clients)
	}
	done := make(chan error, 1)
	go func() { done <- store.Disable(fp) }()
	waitSignal(t, entered, "disable write did not start")

	seen := time.Now().UTC().Truncate(time.Second)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if !store.IsAllowed(fp) {
			t.Error("disable published before write finished")
		}
		if entry, ok := store.Lookup(fp); !ok || !entry.Enabled {
			t.Errorf("lookup saw uncommitted disable: %+v", entry)
		}
		if len(store.List()) != 1 {
			t.Error("list blocked or lost entry")
		}
		if err := store.TouchLastSeen(fp, seen); err != nil {
			t.Errorf("touch blocked or failed: %v", err)
		}
	}()
	waitSignal(t, finished, "reads or touch blocked on disk write")
	close(release)
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if entry, _ := store.Lookup(fp); entry.Enabled || !entry.LastSeen.Equal(seen) {
		t.Fatalf("reconciled entry = %+v", entry)
	}
	store.write = writeClients
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := openInternalRegistry(t, dir).Lookup(fp)
	if reloaded.Enabled || !reloaded.LastSeen.Equal(seen) {
		t.Fatalf("reloaded entry = %+v", reloaded)
	}
}

func TestFailedBlockedWriteKeepsAuthAndDirtyLastSeen(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	notified := false
	store.SetChangeListener(func(string) { notified = true })
	entered := make(chan struct{})
	release := make(chan struct{})
	store.write = func(string, map[string]Client) error {
		close(entered)
		<-release
		return errors.New("disk full")
	}
	done := make(chan error, 1)
	go func() { done <- store.Disable(fp) }()
	waitSignal(t, entered, "disable write did not start")

	seen := time.Now().UTC().Truncate(time.Second)
	if err := store.TouchLastSeen(fp, seen); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := waitResult(t, done); err == nil {
		t.Fatal("expected write failure")
	}
	if !store.IsAllowed(fp) || notified {
		t.Fatal("failed write published authorization change or notified listener")
	}
	store.write = writeClients
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := openInternalRegistry(t, dir).Lookup(fp)
	if !reloaded.Enabled || !reloaded.LastSeen.Equal(seen) {
		t.Fatalf("pending last seen lost after failed mutation: %+v", reloaded)
	}
}

func TestTouchDuringReportBuildPreservesBoth(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	store.write = func(path string, clients map[string]Client) error {
		close(entered)
		<-release
		return writeClients(path, clients)
	}
	done := make(chan error, 1)
	go func() { done <- store.ReportBuild(fp, "20261208.010203") }()
	waitSignal(t, entered, "report build write did not start")

	seen := time.Now().UTC().Truncate(time.Second)
	if err := store.TouchLastSeen(fp, seen); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
	store.write = writeClients
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := openInternalRegistry(t, dir).Lookup(fp)
	if reloaded.BuildID != "20261208.010203" || !reloaded.LastSeen.Equal(seen) {
		t.Fatalf("reloaded entry = %+v", reloaded)
	}
}

func TestTouchDuringFlushRemainsDirty(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	first := time.Now().UTC().Truncate(time.Second)
	second := first.Add(10 * time.Second)
	if err := store.TouchLastSeen(fp, first); err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	store.write = func(path string, clients map[string]Client) error {
		if writes.Add(1) == 1 {
			close(entered)
			<-release
		}
		return writeClients(path, clients)
	}
	done := make(chan error, 1)
	go func() { done <- store.FlushLastSeen() }()
	waitSignal(t, entered, "first flush did not start")
	if err := store.TouchLastSeen(fp, second); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 2 {
		t.Fatalf("writes = %d; want 2", writes.Load())
	}
	reloaded, _ := openInternalRegistry(t, dir).Lookup(fp)
	if !reloaded.LastSeen.Equal(second) {
		t.Fatalf("second timestamp lost: %+v", reloaded)
	}
}

func TestRemoveWhileLastSeenDirtyNeverReappears(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	first := time.Now().UTC().Truncate(time.Second)
	if err := store.TouchLastSeen(fp, first); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	store.write = func(path string, clients map[string]Client) error {
		close(entered)
		<-release
		return writeClients(path, clients)
	}
	done := make(chan error, 1)
	go func() { done <- store.Remove(fp) }()
	waitSignal(t, entered, "remove write did not start")
	if err := store.TouchLastSeen(fp, first.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Lookup(fp); ok {
		t.Fatal("removed client remained in memory")
	}
	store.write = writeClients
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	if len(openInternalRegistry(t, dir).List()) != 0 {
		t.Fatal("removed client reappeared after flush")
	}
}

func TestFlushBatchesMultipleClientsAndRetriesFailures(t *testing.T) {
	dir := t.TempDir()
	store := openInternalRegistry(t, dir)
	alpha := testFingerprint("alpha")
	beta := testFingerprint("beta")
	if _, err := store.Add("Alpha", alpha); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add("Beta", beta); err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	var notified atomic.Int32
	failWrite := false
	store.SetChangeListener(func(string) { notified.Add(1) })
	store.write = func(path string, clients map[string]Client) error {
		writes.Add(1)
		if failWrite {
			return errors.New("temporary failure")
		}
		return writeClients(path, clients)
	}
	base := time.Now().UTC().Truncate(time.Second)
	for index := range 5 {
		seen := base.Add(time.Duration(index) * time.Second)
		if err := store.TouchLastSeen(alpha, seen); err != nil {
			t.Fatal(err)
		}
		if err := store.TouchLastSeen(beta, seen); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.TouchLastSeen(alpha, base); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 0 || notified.Load() != 0 {
		t.Fatalf("touch wrote or notified: writes=%d notified=%d", writes.Load(), notified.Load())
	}
	failWrite = true
	if err := store.FlushLastSeen(); err == nil {
		t.Fatal("expected failed flush")
	}
	failWrite = false
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 2 || notified.Load() != 0 {
		t.Fatalf("unexpected flush counts: writes=%d notified=%d", writes.Load(), notified.Load())
	}
	// Repeating equal or older timestamps leaves the registry clean.
	want := base.Add(4 * time.Second)
	if err := store.TouchLastSeen(alpha, want); err != nil {
		t.Fatal(err)
	}
	if err := store.TouchLastSeen(alpha, want.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.FlushLastSeen(); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 2 {
		t.Fatalf("clean flush wrote disk: writes=%d", writes.Load())
	}
	reloaded := openInternalRegistry(t, dir)
	for _, fp := range []string{alpha, beta} {
		entry, ok := reloaded.Lookup(fp)
		if !ok || !entry.LastSeen.Equal(want) {
			t.Fatalf("entry %s = %+v; want %v", fp, entry, want)
		}
	}
}

func TestReentrantListenerMutatesWithoutDeadlock(t *testing.T) {
	store := openInternalRegistry(t, t.TempDir())
	alpha := testFingerprint("alpha")
	beta := testFingerprint("beta")
	if _, err := store.Add("Alpha", alpha); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add("Beta", beta); err != nil {
		t.Fatal(err)
	}
	var reentered atomic.Bool
	done := make(chan error, 1)
	store.SetChangeListener(func(changed string) {
		if !reentered.CompareAndSwap(false, true) {
			return
		}
		_, _ = store.Lookup(changed)
		if err := store.TouchLastSeen(beta, time.Now().UTC()); err != nil {
			done <- err
			return
		}
		if err := store.Disable(beta); err != nil {
			done <- err
			return
		}
		done <- store.FlushLastSeen()
	})
	if err := store.Disable(alpha); err != nil {
		t.Fatal(err)
	}
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
	if store.IsAllowed(alpha) || store.IsAllowed(beta) {
		t.Fatal("reentrant mutation did not commit")
	}
}

func TestTouchLastSeenRejectsZeroAndKeepsDisabledClients(t *testing.T) {
	store := openInternalRegistry(t, t.TempDir())
	fp := testFingerprint("alpha")
	if _, err := store.Add("Alpha", fp); err != nil {
		t.Fatal(err)
	}
	if err := store.Disable(fp); err != nil {
		t.Fatal(err)
	}
	if err := store.TouchLastSeen(fp, time.Time{}); err == nil {
		t.Fatal("zero timestamp accepted")
	}
	seen := time.Now().UTC().Truncate(time.Second)
	if err := store.TouchLastSeen(fp, seen); err != nil {
		t.Fatal(err)
	}
	entry, ok := store.Lookup(fp)
	if !ok || entry.Enabled || !entry.LastSeen.Equal(seen) {
		t.Fatalf("disabled client touch = %+v", entry)
	}
}

func openInternalRegistry(t *testing.T, dir string) *Registry {
	t.Helper()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func testFingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func waitSignal(t *testing.T, ch <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal(message)
	}
}

func waitResult(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for registry operation")
		return nil
	}
}

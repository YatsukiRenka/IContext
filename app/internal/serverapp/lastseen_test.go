package serverapp

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
	"icontext/internal/pairing"
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/tunnel"
)

func newLastSeenServer(t *testing.T, clientName string) (*App, string, config.Server, []byte) {
	t.Helper()
	dir := t.TempDir()
	app, err := Open(dir, Options{Protector: logProtector{}})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.GatewayPort = freeLocalPort(t)
	settings.LANEnabled = false
	settings.Targets = map[string]string{}
	settings.Relay = config.Relay{Addr: "127.0.0.1", Port: 7000, Token: "fake-token", SecretKey: "fake-secret"}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	pairData, err := app.AddClient(clientName)
	if err != nil {
		t.Fatal(err)
	}
	return app, dir, settings, pairData
}

func TestShortSessionDisconnectPersistsBeforePeriodicTick(t *testing.T) {
	app, dir, settings, pairData := newLastSeenServer(t, "short")
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Stop()

	session := dialPaired(t, pairData, settings.GatewayPort)
	session.Close()

	fp := app.Clients()[0].Fingerprint
	waitLastSeenPersisted(t, dir, fp, "disconnect did not flush last seen before periodic tick")
}

func TestMultiSessionDisconnectFlushesOnlyOnFinalDisconnect(t *testing.T) {
	app, dir, settings, pairData := newLastSeenServer(t, "multi")
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Stop()

	first := dialPaired(t, pairData, settings.GatewayPort)
	second := dialPaired(t, pairData, settings.GatewayPort)
	fp := app.Clients()[0].Fingerprint

	first.Close()
	time.Sleep(100 * time.Millisecond)
	reloaded, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry, _ := reloaded.Lookup(fp); !entry.LastSeen.IsZero() {
		t.Fatalf("partial disconnect flushed disk early: %+v", entry)
	}
	if inMem, _ := app.clients.Lookup(fp); inMem.LastSeen.IsZero() {
		t.Fatal("partial disconnect did not update in-memory last seen")
	}

	second.Close()
	waitLastSeenPersisted(t, dir, fp, "final disconnect did not flush last seen")
}

func waitLastSeenPersisted(t *testing.T, dir, fp, timeoutMsg string) {
	t.Helper()
	var lastErr error
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		reloaded, err := registry.Open(dir)
		if err != nil {
			lastErr = err
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if entry, ok := reloaded.Lookup(fp); ok && !entry.LastSeen.IsZero() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lastErr != nil {
		t.Fatalf("%s (last read error: %v)", timeoutMsg, lastErr)
	}
	t.Fatal(timeoutMsg)
}

func TestShutdownFlushesFinalActivityAndSettingsReplacementCleansUp(t *testing.T) {
	app, dir, settings, pairData := newLastSeenServer(t, "shutdown")
	ctx, cancel := context.WithCancel(context.Background())
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	session := dialPaired(t, pairData, settings.GatewayPort)
	defer session.Close()

	fp := app.Clients()[0].Fingerprint
	// Trigger settings replacement while connected.
	next := app.Settings()
	next.GatewayPort = freeLocalPort(t)
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	reloaded, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := reloaded.Lookup(fp); !ok || entry.LastSeen.IsZero() {
		t.Fatalf("settings replacement lost final last seen: %+v", entry)
	}

	cancel()
	app.Stop()
	reloaded, err = registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := reloaded.Lookup(fp); !ok || entry.LastSeen.IsZero() {
		t.Fatalf("shutdown lost final last seen: %+v", entry)
	}
}

func TestFlushErrorDoesNotClearUnrelatedLastError(t *testing.T) {
	dir := t.TempDir()
	clients, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("a", 64)
	if _, err := clients.Add("laptop", fp); err != nil {
		t.Fatal(err)
	}
	if err := clients.TouchLastSeen(fp, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var lines []string
	events := applog.NewRecorder(func(line string) {
		mu.Lock()
		lines = append(lines, line)
		mu.Unlock()
	})
	run := &runtime{
		clients:   clients,
		events:    events,
		lastError: "unrelated listener failure",
	}
	// Block clients.json replacement with a directory to force FlushLastSeen failure.
	path := filepath.Join(dir, "clients.json")
	backup := path + ".bak"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	run.flushLastSeen()
	if !strings.Contains(run.lastSeenError, "save clients.json") {
		t.Fatalf("flush error not recorded: %q", run.lastSeenError)
	}
	if run.lastError != "unrelated listener failure" {
		t.Fatalf("flush error overwrote unrelated lastError: %q", run.lastError)
	}
	if err := os.Rename(path, path+".dir"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	run.flushLastSeen()
	if run.lastSeenError != "" {
		t.Fatalf("successful flush did not clear lastSeenError: %q", run.lastSeenError)
	}
	if run.lastError != "unrelated listener failure" {
		t.Fatalf("successful flush cleared unrelated lastError: %q", run.lastError)
	}
	mu.Lock()
	joined := strings.Join(lines, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "last seen flush failed:") {
		t.Fatalf("flush error was not logged: %s", joined)
	}
	run.touchLastSeen(strings.Repeat("b", 64), time.Now().UTC())
	if run.lastSeenError != "" {
		t.Fatalf("touchLastSeen did not ignore ErrNotFound: %q", run.lastSeenError)
	}
}

func TestLastSeenErrorExposedAndClearedOnRecovery(t *testing.T) {
	app, _, _, _ := newLastSeenServer(t, "recover")
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Stop()

	fp := app.Clients()[0].Fingerprint
	app.clients.SetWriteHook(func(func() error) error { return errors.New("disk busy") })
	if err := app.clients.TouchLastSeen(fp, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	app.run.flushLastSeen()
	if got := app.Status().LastError; !strings.Contains(got, "disk busy") {
		t.Fatalf("Status().LastError = %q; want disk busy", got)
	}

	app.clients.SetWriteHook(nil)
	app.run.flushLastSeen()
	if got := app.Status().LastError; got != "" {
		t.Fatalf("Status().LastError after recovery = %q; want empty", got)
	}
	if app.run.lastSeenError != "" {
		t.Fatalf("lastSeenError after recovery = %q; want empty", app.run.lastSeenError)
	}

	app.run.mu.Lock()
	app.run.lastError = "unrelated runtime error"
	app.run.mu.Unlock()
	app.clients.SetWriteHook(func(func() error) error { return errors.New("disk busy again") })
	if err := app.clients.TouchLastSeen(fp, time.Now().UTC().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	app.run.flushLastSeen()
	if got := app.Status().LastError; got != "unrelated runtime error" {
		t.Fatalf("flush failure hid unrelated runtime error: %q", got)
	}
	if !strings.Contains(app.run.lastSeenError, "disk busy again") {
		t.Fatalf("lastSeenError not recorded: %q", app.run.lastSeenError)
	}

	app.clients.SetWriteHook(nil)
	app.run.flushLastSeen()
	if app.run.lastSeenError != "" {
		t.Fatalf("lastSeenError not cleared on recovery: %q", app.run.lastSeenError)
	}
	if got := app.Status().LastError; got != "unrelated runtime error" {
		t.Fatalf("recovery cleared unrelated runtime error: %q", got)
	}
}

func dialPaired(t *testing.T, pairData []byte, port int) *tunnel.Session {
	t.Helper()
	paired, err := pairing.Import(pairData)
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig, err := pki.ClientTLSConfig([]byte(paired.CACertPEM), []byte(paired.ClientCertPEM), []byte(paired.ClientKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := tunnel.Dial(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

package relay

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/server"
	"github.com/fatedier/golib/log"

	"icontext/internal/applog"
	"icontext/internal/config"
)

func TestSTCPRoundTripAndRestart(t *testing.T) {
	settings := testFRPS(t)
	settings.ProxyName = "icontext-gateway-selftest"
	backendPort := echoServer(t, nil)
	visitorPort := freePort(t)
	serverDir, clientDir := t.TempDir(), t.TempDir()
	proxy, err := NewServer(serverDir, settings, backendPort)
	if err != nil {
		t.Fatal(err)
	}
	changes := make(chan Status, 128)
	proxy.SetStatusListener(func(status Status) { changes <- status })
	visitor, err := NewClient(clientDir, settings, visitorPort)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(proxy.Stop)
	t.Cleanup(visitor.Stop)
	if err := proxy.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := visitor.Start(ctx); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte{0, 1, 2, 127, 128, 255}, 8192)
	waitRoundTrip(t, visitorPort, payload, payload)
	assertLoggedIn(t, proxy.Status())
	assertLoggedIn(t, visitor.Status())
	if err := proxy.UpdateConfig(settings, echoServer(t, []byte("new:"))); err != nil {
		t.Fatal(err)
	}
	waitRoundTrip(t, visitorPort, []byte("request"), []byte("new:request"))
	newPort := freePort(t)
	if err := visitor.UpdateConfig(settings, newPort); err != nil {
		t.Fatal(err)
	}
	waitRoundTrip(t, newPort, []byte("moved"), []byte("new:moved"))
	assertPortFree(t, visitorPort)
	invalid := settings
	invalid.Port = -1
	if err := visitor.UpdateConfig(invalid, newPort); err == nil {
		t.Fatal("invalid config accepted")
	}
	waitRoundTrip(t, newPort, []byte("kept"), []byte("new:kept"))
	cancel()
	visitor.Stop()
	proxy.Stop()
	if proxy.Status().Running || visitor.Status().Running {
		t.Fatal("relay still running after stop")
	}
	sawLogin, sawLogout := false, false
	for len(changes) > 0 {
		status := <-changes
		if status.LoggedIn {
			sawLogin = true
		}
		if sawLogin && !status.LoggedIn {
			sawLogout = true
		}
	}
	if !sawLogin || !sawLogout {
		t.Fatal("relay listener missed login or logout")
	}
	assertPortFree(t, newPort)
	for _, dir := range []string{serverDir, clientDir} {
		data, err := os.ReadFile(filepath.Join(dir, "logs", "frp.log"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte("login to server success")) {
			t.Fatal("relay login not logged")
		}
		if bytes.Contains(data, []byte(settings.Token)) || bytes.Contains(data, []byte(settings.SecretKey)) {
			t.Fatal("secret in relay log")
		}
	}
}

func TestLoginFailureRetriesAndStops(t *testing.T) {
	settings := testFRPS(t)
	settings.Token = "wrong-fake-token"
	visitor, err := NewClient(t.TempDir(), settings, freePort(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer visitor.Stop()
	if err := visitor.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		status := visitor.Status()
		return status.Running && status.LoginKnown && !status.LoggedIn && status.LastError != ""
	})
	if strings.Contains(visitor.Status().LastError, settings.Token) {
		t.Fatal("token in status")
	}
	cancel()
	waitFor(t, func() bool { return !visitor.Status().Running })
}

func TestDisabledAndCanceledStart(t *testing.T) {
	visitor, err := NewClient(t.TempDir(), config.Relay{}, 27210)
	if err != nil {
		t.Fatal(err)
	}
	if err := visitor.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if visitor.Status().Running {
		t.Fatal("disabled relay started")
	}
	visitor.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := visitor.Start(ctx); err == nil {
		t.Fatal("canceled start accepted")
	}
}

func TestLoginObservationPrecedesSecretRedaction(t *testing.T) {
	run := &run{settings: settings{relay: config.Relay{Token: "server", SecretKey: "success"}}, status: Status{Running: true}}
	path := filepath.Join(t.TempDir(), "logs", "frp.log")
	marker, release, err := relayLogs.register(path, run)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	line := "[" + marker + "] login to server success\n"
	if _, err := relayLogs.WriteLog([]byte(line), log.InfoLevel, time.Now()); err != nil {
		t.Fatal(err)
	}
	assertLoggedIn(t, run.snapshot())
	if _, err := relayLogs.WriteLog([]byte("["+marker+"] server error\n"), log.WarnLevel, time.Now()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(run.snapshot().LastError, "server") {
		t.Fatal("secret in last error")
	}
}

func TestRelayTransitionLoggerIgnoresRepeatedTimestampedErrors(t *testing.T) {
	var lines []string
	recorder := applog.NewRecorder(func(line string) { lines = append(lines, line) })
	recorder.Remember("fake-token")
	observe := LogTransitions(recorder)
	for _, stamp := range []string{"12:00:00", "12:00:05"} {
		observe(Status{Running: true, LastError: "2026-12-07 " + stamp + " [W] [icontext-relay-1] login failed fake-token"})
	}
	observe(Status{Running: true, LoggedIn: true, LoginKnown: true})
	observe(Status{Running: true, LoggedIn: true, LoginKnown: true})
	observe(Status{})
	if len(lines) != 4 || lines[0] != "relay logged out" || lines[1] != "relay error: login failed [redacted]" || lines[2] != "relay logged in" || lines[3] != "relay logged out" {
		t.Fatalf("wrong relay transitions: %v", lines)
	}
}

func TestRelayLogRotatesBeforeWriterStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frp.log")
	if err := os.WriteFile(path, []byte("previous relay log"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, applog.MaxSize+1); err != nil {
		t.Fatal(err)
	}
	_, release, err := relayLogs.register(path, &run{})
	if err != nil {
		t.Fatal(err)
	}
	release()
	backup, err := os.Stat(path + ".1")
	if err != nil || backup.Size() != applog.MaxSize+1 {
		t.Fatalf("relay backup missing: %v", err)
	}
}

func testFRPS(t *testing.T) config.Relay {
	t.Helper()
	t.Setenv("http_proxy", "")
	settings := config.Relay{Addr: "127.0.0.1", Port: freePort(t), Enabled: true, Token: "test-frps-token", SecretKey: "test-stcp-secret"}
	cfg := &v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: settings.Port, ProxyBindAddr: "127.0.0.1", Auth: v1.AuthServerConfig{Method: "token", Token: settings.Token}}
	if err := cfg.Complete(); err != nil {
		t.Fatal(err)
	}
	service, err := server.NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); service.Run(ctx) }()
	t.Cleanup(func() { cancel(); service.Close(); <-done })
	return settings
}

func echoServer(t *testing.T, prefix []byte) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go echoConnection(conn, prefix)
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func echoConnection(conn net.Conn, prefix []byte) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	conn.Write(prefix)
	io.Copy(conn, conn)
}

func waitRoundTrip(t *testing.T, port int, request, want []byte) {
	t.Helper()
	var last error
	waitFor(t, func() bool {
		last = roundTrip(port, request, want)
		return last == nil
	})
	if last != nil {
		t.Fatal(last)
	}
}

func roundTrip(port int, request, want []byte) error {
	conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := conn.Write(request); err != nil {
		return err
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func assertPortFree(t *testing.T, port int) {
	t.Helper()
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
}

func assertLoggedIn(t *testing.T, status Status) {
	t.Helper()
	if !status.Running || !status.LoginKnown || !status.LoggedIn {
		t.Fatalf("not logged in: %+v", status)
	}
}

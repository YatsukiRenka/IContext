package serverapp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/discovery"
	"icontext/internal/pairing"
	"icontext/internal/serverapp"
)

type protector struct{ fail bool }

func (protector *protector) Protect(data []byte) ([]byte, error) {
	if protector.fail {
		return nil, errors.New("fake protection failure")
	}
	return []byte(base64.StdEncoding.EncodeToString(data)), nil
}

func (*protector) Unprotect(data []byte) ([]byte, error) {
	return base64.StdEncoding.DecodeString(string(data))
}

func TestIdentityPairingAndClientControls(t *testing.T) {
	dir := t.TempDir()
	options := serverapp.Options{Protector: &protector{}}
	app, err := serverapp.Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Relay = config.Relay{Addr: "127.0.0.1", Port: 7000, Enabled: true, Token: "fake-frp-token", SecretKey: "fake-stcp-secret", ProxyName: "icontext-gateway-selftest"}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-milvus-password"}
	settings.DiscoveryPort = 27391
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	data, err := app.AddClient("test-laptop")
	if err != nil {
		t.Fatal(err)
	}
	paired, err := pairing.Import(data)
	if err != nil {
		t.Fatal(err)
	}
	if paired.ServerID != app.Status().ServerID || paired.Relay.ProxyName != settings.Relay.ProxyName || paired.DiscoveryPort != settings.DiscoveryPort {
		t.Fatal("pairing lost server settings")
	}
	if app.Status().Running {
		t.Fatal("offline pairing started runtime")
	}
	clients := app.Clients()
	if len(clients) != 1 || !clients[0].Enabled || clients[0].Name != "test-laptop" {
		t.Fatal("missing client registry entry")
	}
	fingerprint := clients[0].Fingerprint
	if err := app.SetClientEnabled(fingerprint, false); err != nil {
		t.Fatal(err)
	}
	if app.Clients()[0].Enabled {
		t.Fatal("client not disabled")
	}
	if err := app.SetClientEnabled(fingerprint, true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddClient("test-laptop"); err == nil {
		t.Fatal("duplicate client accepted")
	}
	reopened, err := serverapp.Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Status().ServerID != app.Status().ServerID || reopened.Settings().PKI != settings.PKI {
		t.Fatal("server identity changed on reopen")
	}
	if len(reopened.Clients()) != 1 {
		t.Fatal("client registry not persisted")
	}
	disk, err := os.ReadFile(filepath.Join(dir, "server.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{settings.PKI.CAKeyPEM, settings.PKI.ServerKeyPEM, settings.Relay.Token, settings.Relay.SecretKey, settings.Milvus.Password} {
		if bytes.Contains(disk, []byte(secret)) {
			t.Fatal("plaintext secret in server config")
		}
	}
	if err := app.RemoveClient(fingerprint); err != nil {
		t.Fatal(err)
	}
	if len(app.Clients()) != 0 {
		t.Fatal("client not removed")
	}
}

func TestRuntimeLANSettingsRollbackAndCancellation(t *testing.T) {
	var discoveryStarts atomic.Int32
	logs := make(chan string, 64)
	options := serverapp.Options{
		Protector: &protector{},
		Log:       func(line string) { logs <- line },
		Listen: func(network, address string) (net.Listener, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if host != "0.0.0.0" && host != "127.0.0.1" {
				return nil, errors.New("wrong bind host")
			}
			return net.Listen(network, net.JoinHostPort("127.0.0.1", port))
		},
		NewResponder: func(id string, port int, address string) (serverapp.Responder, error) {
			discoveryStarts.Add(1)
			_, discoveryPort, _ := net.SplitHostPort(address)
			return discovery.NewResponder(id, port, net.JoinHostPort("127.0.0.1", discoveryPort))
		},
	}
	dir := t.TempDir()
	app, err := serverapp.Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.GatewayPort, settings.DiscoveryPort = freePort(t), freeUDPPort(t)
	settings.Targets = map[string]string{}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer app.Stop()
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if status := app.Status(); !status.Running || !status.LANListening || !status.Discovering {
		t.Fatalf("LAN not started: %+v", status)
	}
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	bad := app.Settings()
	bad.GatewayPort = occupied.Addr().(*net.TCPAddr).Port
	if err := app.UpdateSettings(bad); err == nil {
		t.Fatal("occupied port accepted")
	}
	stored, err := config.LoadServer(dir, options.Protector)
	if err != nil {
		t.Fatal(err)
	}
	if !app.Status().Running || app.Settings().GatewayPort != settings.GatewayPort || stored.GatewayPort != settings.GatewayPort {
		t.Fatal("failed update did not roll back")
	}
	next := app.Settings()
	next.LANEnabled = false
	if err := app.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if status := app.Status(); status.LANListening || status.Discovering || !status.Running {
		t.Fatal("LAN responder survived LAN disable")
	}
	if discoveryStarts.Load() != 2 {
		t.Fatalf("discovery starts = %d", discoveryStarts.Load())
	}
	cancel()
	app.Stop()
	var transitions []string
	for len(logs) > 0 {
		line := <-logs
		if strings.HasPrefix(line, "LAN listener ") {
			transitions = append(transitions, line)
		}
	}
	if len(transitions) != 4 || !strings.Contains(transitions[0], " on address=") || transitions[1] != "LAN listener off" || !strings.Contains(transitions[2], " on address=") || transitions[3] != "LAN listener off" {
		t.Fatalf("wrong LAN transitions across rollback and disable: %v", transitions)
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(settings.GatewayPort)))
	if err != nil {
		t.Fatal("gateway port not released:", err)
	}
	listener.Close()
}

func TestProtectionFailurePreservesRuntime(t *testing.T) {
	protector := &protector{}
	app, err := serverapp.Open(t.TempDir(), serverapp.Options{Protector: protector})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.GatewayPort, settings.LANEnabled, settings.Targets = freePort(t), false, map[string]string{}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Stop()
	protector.fail = true
	next := app.Settings()
	next.GatewayPort = freePort(t)
	if err := app.UpdateSettings(next); err == nil {
		t.Fatal("protection failure ignored")
	}
	if !app.Status().Running || app.Settings().GatewayPort != settings.GatewayPort {
		t.Fatal("protection failure interrupted runtime")
	}
}

func TestInvalidPKINeverReplaced(t *testing.T) {
	dir := t.TempDir()
	settings := config.DefaultServer()
	settings.PKI.CACertPEM = "broken-certificate"
	if err := config.SaveServer(dir, settings, &protector{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := serverapp.Open(dir, serverapp.Options{Protector: &protector{}}); err == nil {
		t.Fatal("corrupt PKI accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("corrupt identity replaced")
	}
}

func TestHealthAuthenticationAndTCPProbe(t *testing.T) {
	var connections atomic.Int32
	milvus := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v2/vectordb/collections/list" || request.Header.Get("Authorization") != "Bearer fake-user:fake-password" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		writer.Write([]byte(`{"code":0,"data":[]}`))
	}))
	milvus.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	milvus.Start()
	defer milvus.Close()
	tei := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/health" || request.Header.Get("Authorization") != "" {
			writer.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer tei.Close()
	app := healthApp(t, milvus.URL, tei.URL)
	health := app.CheckHealth(context.Background())
	if !health.Milvus.Healthy || !health.Milvus.TCP || !health.TEI.Healthy || !health.TEI.TCP {
		t.Fatalf("unhealthy: %+v", health)
	}
	if connections.Load() < 2 {
		t.Fatal("Milvus TCP probe missing")
	}
}

func TestHealthTimeoutsShareNoExtraBudget(t *testing.T) {
	blocked := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		io.Copy(io.Discard, request.Body)
		<-request.Context().Done()
	}))
	defer blocked.Close()
	app := healthApp(t, blocked.URL, blocked.URL)
	start := time.Now()
	health := app.CheckHealth(context.Background())
	elapsed := time.Since(start)
	if health.Milvus.Healthy || health.TEI.Healthy || !health.Milvus.TCP {
		t.Fatal("blocked target reported healthy")
	}
	if elapsed < 1800*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("health timeout elapsed %s", elapsed)
	}
}

func TestHealthRejectsAPIErrorsAndRedirects(t *testing.T) {
	var followed atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) { followed.Add(1) }))
	defer destination.Close()
	for _, body := range []string{`{"code":1}`, `{}`, `invalid`} {
		assertUnhealthyMilvus(t, body)
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, destination.URL, http.StatusFound)
	}))
	defer redirect.Close()
	health := healthApp(t, redirect.URL, redirect.URL).CheckHealth(context.Background())
	if health.Milvus.Healthy || health.TEI.Healthy || followed.Load() != 0 {
		t.Fatal("health followed redirect or accepted it")
	}
}

func assertUnhealthyMilvus(t *testing.T, body string) {
	t.Helper()
	backend := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) { writer.Write([]byte(body)) }))
	defer backend.Close()
	health := healthApp(t, backend.URL, backend.URL).CheckHealth(context.Background())
	if health.Milvus.Healthy || !health.Milvus.TCP {
		t.Fatal("invalid API response accepted")
	}
}

func healthApp(t *testing.T, milvus, tei string) *serverapp.App {
	t.Helper()
	app, err := serverapp.Open(t.TempDir(), serverapp.Options{Protector: &protector{}})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.Targets = map[string]string{"milvus": strings.TrimPrefix(milvus, "http://"), "embed": strings.TrimPrefix(tei, "http://")}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	if err := app.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	return app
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

func freeUDPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := listener.LocalAddr().(*net.UDPAddr).Port
	listener.Close()
	return port
}

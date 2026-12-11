package clientapp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	frps "github.com/fatedier/frp/server"

	"icontext/internal/clientapp"
	"icontext/internal/config"
	"icontext/internal/discovery"
	"icontext/internal/pathsel"
	"icontext/internal/serverapp"
)

type protector struct{}

func (protector) Protect(data []byte) ([]byte, error) {
	return []byte(base64.StdEncoding.EncodeToString(data)), nil
}
func (protector) Unprotect(data []byte) ([]byte, error) {
	return base64.StdEncoding.DecodeString(string(data))
}

type networkSource struct{ changes chan struct{} }

func (source *networkSource) Changes() <-chan struct{} { return source.changes }
func (*networkSource) Close() error                    { return nil }

func TestCoresForwardLANAndRelayAndRevoke(t *testing.T) {
	logs := make(chan string, 256)
	relay := startFRPS(t)
	milvus, tei := startBackends(t)
	serverDir := t.TempDir()
	server := openServer(t, serverDir)
	settings := server.Settings()
	settings.GatewayPort, settings.DiscoveryPort = freePort(t), freeUDPPort(t)
	settings.Relay = relay
	settings.Targets = map[string]string{"milvus": strings.TrimPrefix(milvus.URL, "http://"), "embed": strings.TrimPrefix(tei.URL, "http://")}
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	if err := server.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	pair, err := server.AddClient("test-laptop")
	if err != nil {
		t.Fatal(err)
	}
	var changes chan struct{}
	dir := t.TempDir()
	client, err := clientapp.Open(dir, clientapp.Options{
		Protector: protector{},
		Log:       func(line string) { logs <- line },
		Discover: func(ctx context.Context, id string, port int) []netip.AddrPort {
			return discovery.Probe(ctx, id, port, 75*time.Millisecond, discovery.WithTargets(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))))
		},
		NewNetworkSource: func() (pathsel.NetworkChangeSource, error) {
			changes = make(chan struct{}, 1)
			return &networkSource{changes}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	local := client.Settings()
	local.VisitorPort = freePort(t)
	local.Listeners = map[string]config.Listener{"milvus": {Port: freePort(t), Enabled: true}, "embed": {Port: freePort(t), Enabled: true}}
	if err := client.UpdateSettings(local); err != nil {
		t.Fatal(err)
	}
	if err := client.ImportPairing(pair); err != nil {
		t.Fatal(err)
	}
	if client.Settings().Listeners["milvus"].Port != local.Listeners["milvus"].Port || client.Settings().VisitorPort != local.VisitorPort {
		t.Fatal("import reset local ports")
	}
	if client.Settings().DiscoveryPort != settings.DiscoveryPort {
		t.Fatal("import lost discovery port")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer server.Stop()
	defer client.Stop()
	if err := server.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathLAN)
	assertBackends(t, client)
	waitFor(t, func() bool {
		clients := server.Clients()
		return len(clients) == 1 && clients[0].Connection.Connected && clients[0].Connection.BytesIn > 0 && clients[0].Connection.BytesOut > 0
	})
	assertClientRollback(t, client, dir)
	settings = server.Settings()
	settings.LANEnabled = false
	if err := server.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathRelay)
	assertBackends(t, client)
	fingerprint := server.Clients()[0].Fingerprint
	if err := server.SetClientEnabled(fingerprint, false); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathOffline)
	waitFor(t, func() bool { return !server.Clients()[0].Connection.Connected })
	if server.Clients()[0].Enabled {
		t.Fatal("disabled client still enabled")
	}
	if err := server.SetClientEnabled(fingerprint, true); err != nil {
		t.Fatal(err)
	}
	changes <- struct{}{}
	waitPath(t, client, pathsel.PathRelay)
	assertBackends(t, client)
	if err := server.RemoveClient(fingerprint); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathOffline)
	if len(server.Clients()) != 0 {
		t.Fatal("revoked client remains in registry")
	}
	pair, err = server.AddClient("test-laptop")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ImportPairing(pair); err != nil {
		t.Fatal(err)
	}
	waitPath(t, client, pathsel.PathRelay)
	assertBackends(t, client)
	disk, err := os.ReadFile(filepath.Join(dir, "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{client.Settings().ClientKeyPEM, relay.Token, relay.SecretKey, "fake-password"} {
		if bytes.Contains(disk, []byte(secret)) {
			t.Fatal("plaintext secret in imported config")
		}
	}
	cancel()
	client.Stop()
	server.Stop()
	var lines []string
	for len(logs) > 0 {
		lines = append(lines, <-logs)
	}
	joined := strings.Join(lines, "\n")
	for _, event := range []string{"path lan address=", "path relay address=", "path offline address=", "relay logged in", "relay logged out", "listener embed enabled=true listening=false", "pairing imported"} {
		if !strings.Contains(joined, event) {
			t.Fatalf("client integration did not log %q", event)
		}
	}
	for _, secret := range []string{client.Settings().ClientKeyPEM, relay.Token, relay.SecretKey, "fake-password"} {
		if strings.Contains(joined, secret) {
			t.Fatal("client integration log exposed a secret")
		}
	}
	reopened, err := serverapp.Open(serverDir, serverapp.Options{Protector: protector{}})
	if err != nil {
		t.Fatal(err)
	}
	if clients := reopened.Clients(); len(clients) != 1 || clients[0].LastSeen.IsZero() {
		t.Fatal("client last seen was not persisted")
	}
	for _, listener := range local.Listeners {
		assertPortFree(t, listener.Port)
	}
	assertPortFree(t, local.VisitorPort)
}

func TestUnpairedClientWaitsWithoutSideEffects(t *testing.T) {
	dir := t.TempDir()
	client, err := clientapp.Open(dir, clientapp.Options{
		Protector: protector{},
		Listen: func(string, string) (net.Listener, error) {
			t.Error("unpaired client opened listener")
			return nil, errors.New("unexpected listen")
		},
		NewNetworkSource: func() (pathsel.NetworkChangeSource, error) {
			t.Error("unpaired client registered network callback")
			return nil, errors.New("unexpected network source")
		},
		Discover: func(context.Context, string, int) []netip.AddrPort {
			t.Error("unpaired client sent discovery probe")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer client.Stop()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	status := client.Status()
	if !status.Running || status.Paired || status.Connection.Path != pathsel.PathOffline || status.Listeners["milvus"].Listening {
		t.Fatalf("incorrect unpaired status: %+v", status)
	}
	before, err := os.ReadFile(filepath.Join(dir, "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ImportPairing([]byte(`{"version":100}`)); err == nil {
		t.Fatal("bad pairing accepted")
	}
	after, err := os.ReadFile(filepath.Join(dir, "client.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || !client.Status().Running {
		t.Fatal("invalid import changed state")
	}
}

func assertClientRollback(t *testing.T, client *clientapp.App, dir string) {
	t.Helper()
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	previous := client.Settings()
	next := client.Settings()
	next.Listeners["embed"] = config.Listener{Port: occupied.Addr().(*net.TCPAddr).Port, Enabled: true}
	if err := client.UpdateSettings(next); err == nil {
		t.Fatal("occupied port accepted")
	}
	stored, err := config.LoadClient(dir, protector{})
	if err != nil {
		t.Fatal(err)
	}
	if !client.Status().Running || client.Settings().Listeners["embed"] != previous.Listeners["embed"] || stored.Listeners["embed"] != previous.Listeners["embed"] {
		t.Fatal("client update did not roll back")
	}
	waitPath(t, client, pathsel.PathLAN)
	assertBackends(t, client)
}

func assertBackends(t *testing.T, client *clientapp.App) {
	t.Helper()
	httpClient := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	embedAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(client.Settings().Listeners["embed"].Port))
	response, err := httpClient.Get("http://" + embedAddress + "/health")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("TEI HTTP status %d", response.StatusCode)
	}
	milvusAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(client.Settings().Listeners["milvus"].Port))
	request, err := http.NewRequest(http.MethodPost, "http://"+milvusAddress+"/v2/vectordb/collections/list", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer fake-user:fake-password")
	request.Header.Set("Content-Type", "application/json")
	response, err = httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || body.Code != 0 {
		t.Fatal("Milvus request failed")
	}
}

func startBackends(t *testing.T) (*httptest.Server, *httptest.Server) {
	t.Helper()
	milvus := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v2/vectordb/collections/list" || request.Header.Get("Authorization") != "Bearer fake-user:fake-password" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.Copy(io.Discard, request.Body)
		writer.Write([]byte(`{"code":0,"data":[]}`))
	}))
	tei := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/health" {
			writer.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(milvus.Close)
	t.Cleanup(tei.Close)
	return milvus, tei
}

func startFRPS(t *testing.T) config.Relay {
	t.Helper()
	settings := config.Relay{Addr: "127.0.0.1", Port: freePort(t), Enabled: true, ProxyName: "icontext-gateway-selftest", Token: "fake-core-frp-token", SecretKey: "fake-core-stcp-secret"}
	cfg := &v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: settings.Port, ProxyBindAddr: "127.0.0.1", Auth: v1.AuthServerConfig{Method: "token", Token: settings.Token}}
	if err := cfg.Complete(); err != nil {
		t.Fatal(err)
	}
	service, err := frps.NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); service.Run(ctx) }()
	t.Cleanup(func() { cancel(); service.Close(); <-done })
	return settings
}

func openServer(t *testing.T, dir string) *serverapp.App {
	t.Helper()
	server, err := serverapp.Open(dir, serverapp.Options{
		Protector: protector{},
		Listen: func(network, address string) (net.Listener, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			return net.Listen(network, net.JoinHostPort("127.0.0.1", port))
		},
		NewResponder: func(id string, port int, address string) (serverapp.Responder, error) {
			_, discoveryPort, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			return discovery.NewResponder(id, port, net.JoinHostPort("127.0.0.1", discoveryPort))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func waitPath(t *testing.T, client *clientapp.App, want string) {
	t.Helper()
	waitFor(t, func() bool { return client.Status().Connection.Path == want })
}

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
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

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	conn.Close()
	return port
}

func assertPortFree(t *testing.T, port int) {
	t.Helper()
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal("port not released:", err)
	}
	listener.Close()
}

package pathsel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
	"icontext/internal/tunnel"
)

type testIdentity struct {
	server      config.Server
	tlsConfig   *tls.Config
	fingerprint string
}

func newIdentity(t *testing.T) testIdentity {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	server, err := pki.NewServer(ca)
	if err != nil {
		t.Fatal(err)
	}
	client, err := pki.NewClient(ca, "pathsel-test")
	if err != nil {
		t.Fatal(err)
	}
	caPEM, _ := identityPEM(t, ca)
	serverPEM, serverKey := identityPEM(t, server)
	clientPEM, clientKey := identityPEM(t, client)
	tlsConfig, err := pki.ClientTLSConfig(caPEM, clientPEM, clientKey)
	if err != nil {
		t.Fatal(err)
	}
	return testIdentity{
		server: config.Server{PKI: config.ServerPKI{
			CACertPEM: string(caPEM), ServerCertPEM: string(serverPEM), ServerKeyPEM: string(serverKey),
		}},
		tlsConfig: tlsConfig, fingerprint: pki.Fingerprint(client.Certificate),
	}
}

func identityPEM(t *testing.T, identity *pki.Identity) ([]byte, []byte) {
	t.Helper()
	cert, key, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

type testGateway struct {
	*tunnel.Gateway
	address string
}

func startGateway(t *testing.T, identity testIdentity, address, target string) *testGateway {
	t.Helper()
	clients, err := registry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clients.Add("pathsel-test", identity.fingerprint); err != nil {
		t.Fatal(err)
	}
	server := identity.server
	server.Targets = map[string]string{"echo": target}
	gateway, err := tunnel.NewGateway(server, clients)
	if err != nil {
		t.Fatal(err)
	}
	listener := listen(t, address)
	served := make(chan error, 1)
	go func() { served <- gateway.Serve(listener) }()
	t.Cleanup(func() {
		gateway.Close()
		if err := <-served; err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("gateway Serve: %v", err)
		}
	})
	return &testGateway{gateway, listener.Addr().String()}
}

func listen(t *testing.T, address string) net.Listener {
	t.Helper()
	if address == "" {
		address = "127.0.0.1:0"
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func unusedAddress(t *testing.T) string {
	t.Helper()
	listener := listen(t, "")
	address := listener.Addr().String()
	listener.Close()
	return address
}

func startTCPServer(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	listener := listen(t, "")
	var mu sync.Mutex
	var wait sync.WaitGroup
	connections := make(map[net.Conn]struct{})
	closed := false
	wait.Add(1)
	go func() {
		defer wait.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			if closed {
				mu.Unlock()
				conn.Close()
				return
			}
			connections[conn] = struct{}{}
			wait.Add(1)
			mu.Unlock()
			go func() {
				defer wait.Done()
				defer conn.Close()
				handle(conn)
				mu.Lock()
				delete(connections, conn)
				mu.Unlock()
			}()
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		mu.Lock()
		closed = true
		for conn := range connections {
			conn.Close()
		}
		mu.Unlock()
		wait.Wait()
	})
	return listener.Addr().String()
}

func echoTarget(t *testing.T, prefix string) string {
	t.Helper()
	return startTCPServer(t, func(conn net.Conn) {
		var packet [1024]byte
		for {
			n, err := conn.Read(packet[:])
			if err != nil {
				return
			}
			if _, err := conn.Write(append([]byte(prefix), packet[:n]...)); err != nil {
				return
			}
		}
	})
}

func startManager(t *testing.T, options Options) *Manager {
	t.Helper()
	manager, err := NewManager(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return manager
}

func waitPath(t *testing.T, manager *Manager, path string) *tunnel.Session {
	t.Helper()
	eventually(t, 2*time.Second, func() bool {
		session, err := manager.Current()
		return manager.Status().Path == path && err == nil && session != nil
	})
	session, err := manager.Current()
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func eventually(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not become true before timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func openStream(t *testing.T, session *tunnel.Session) *tunnel.Stream {
	t.Helper()
	conn, err := session.Open("echo")
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	t.Cleanup(func() { conn.Close() })
	return conn.(*tunnel.Stream)
}

func roundTrip(t *testing.T, stream net.Conn, prefix string) {
	t.Helper()
	const payload = "payload"
	if _, err := stream.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	response := make([]byte, len(prefix)+len(payload))
	if _, err := io.ReadFull(stream, response); err != nil {
		t.Fatal(err)
	}
	if string(response) != prefix+payload {
		t.Fatalf("response = %q; want %q", response, prefix+payload)
	}
}

type fakeNetworkSource struct {
	changes chan struct{}
	once    sync.Once
}

var _ NetworkChangeSource = (*fakeNetworkSource)(nil)

func newFakeNetworkSource(t *testing.T) *fakeNetworkSource {
	source := &fakeNetworkSource{changes: make(chan struct{}, 1)}
	t.Cleanup(func() { source.Close() })
	return source
}

func (source *fakeNetworkSource) Changes() <-chan struct{} {
	return source.changes
}

func (source *fakeNetworkSource) Close() error {
	source.once.Do(func() { close(source.changes) })
	return nil
}

func (source *fakeNetworkSource) signal() {
	select {
	case source.changes <- struct{}{}:
	default:
	}
}

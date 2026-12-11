package tunnel

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"icontext/internal/config"
	"icontext/internal/pki"
	"icontext/internal/registry"
)

type fixture struct {
	gateway     *Gateway
	clients     *registry.Registry
	ca          *pki.Identity
	tlsConfig   *tls.Config
	fingerprint string
	address     string
	served      chan error
}

func newFixture(t *testing.T, targets map[string]string, configure func(*Gateway)) *fixture {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	server, err := pki.NewServer(ca)
	if err != nil {
		t.Fatal(err)
	}
	client, err := pki.NewClient(ca, "test-client")
	if err != nil {
		t.Fatal(err)
	}
	clients, err := registry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := pki.Fingerprint(client.Certificate)
	if _, err := clients.Add("test-client", fingerprint); err != nil {
		t.Fatal(err)
	}
	gateway, err := NewGateway(serverConfig(t, ca, server, targets), clients)
	if err != nil {
		t.Fatal(err)
	}
	if configure != nil {
		configure(gateway)
	}
	listener := listenLoopback(t)
	fixture := &fixture{gateway, clients, ca, clientConfig(t, ca, client), fingerprint, listener.Addr().String(), make(chan error, 1)}
	go func() { fixture.served <- gateway.Serve(listener) }()
	t.Cleanup(func() {
		gateway.Close()
		if err := <-fixture.served; err != nil && err != net.ErrClosed {
			t.Errorf("gateway Serve: %v", err)
		}
	})
	return fixture
}

func serverConfig(t *testing.T, ca, server *pki.Identity, targets map[string]string) config.Server {
	t.Helper()
	caPEM, _ := pemBytes(t, ca)
	certPEM, keyPEM := pemBytes(t, server)
	return config.Server{Targets: targets, PKI: config.ServerPKI{
		CACertPEM: string(caPEM), ServerCertPEM: string(certPEM), ServerKeyPEM: string(keyPEM),
	}}
}

func clientConfig(t *testing.T, ca, client *pki.Identity) *tls.Config {
	t.Helper()
	caPEM, _ := pemBytes(t, ca)
	certPEM, keyPEM := pemBytes(t, client)
	tlsConfig, err := pki.ClientTLSConfig(caPEM, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return tlsConfig
}

func pemBytes(t *testing.T, identity *pki.Identity) ([]byte, []byte) {
	t.Helper()
	certPEM, keyPEM, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	return certPEM, keyPEM
}

func (fixture *fixture) dial(t *testing.T) *Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := Dial(ctx, fixture.address, fixture.tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func (fixture *fixture) snapshot(t *testing.T) ClientSnapshot {
	t.Helper()
	for _, client := range fixture.gateway.Snapshot() {
		if client.Fingerprint == fixture.fingerprint {
			return client
		}
	}
	t.Fatal("client missing from snapshot")
	return ClientSnapshot{}
}

func (fixture *fixture) rawSession(t *testing.T) *yamux.Session {
	t.Helper()
	raw, err := net.DialTimeout("tcp", fixture.address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn := tls.Client(raw, fixture.tlsConfig)
	conn.SetDeadline(time.Now().Add(time.Second))
	if err := conn.Handshake(); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	conn.SetDeadline(time.Time{})
	session, err := yamux.Client(conn, muxConfig())
	if err != nil {
		raw.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		raw.Close()
		session.Close()
	})
	return session
}

func listenLoopback(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func openStream(t *testing.T, session *Session, target string) net.Conn {
	t.Helper()
	stream, err := session.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(15 * time.Second))
	t.Cleanup(func() { stream.Close() })
	return stream
}

func eventually(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not become true before timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func echo(conn net.Conn) {
	io.Copy(conn, conn)
}

type testTarget struct {
	listener net.Listener
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	closed   bool
	wait     sync.WaitGroup
	once     sync.Once
}

func startTarget(t *testing.T, handle func(net.Conn)) *testTarget {
	t.Helper()
	target := &testTarget{listener: listenLoopback(t), conns: make(map[net.Conn]struct{})}
	target.wait.Add(1)
	go target.serve(handle)
	t.Cleanup(target.close)
	return target
}

func (target *testTarget) address() string {
	return target.listener.Addr().String()
}

func (target *testTarget) serve(handle func(net.Conn)) {
	defer target.wait.Done()
	for {
		conn, err := target.listener.Accept()
		if err != nil {
			return
		}
		if !target.add(conn) {
			conn.Close()
			return
		}
		go target.handle(conn, handle)
	}
}

func (target *testTarget) add(conn net.Conn) bool {
	target.mu.Lock()
	defer target.mu.Unlock()
	if target.closed {
		return false
	}
	target.conns[conn] = struct{}{}
	target.wait.Add(1)
	return true
}

func (target *testTarget) handle(conn net.Conn, handle func(net.Conn)) {
	defer target.wait.Done()
	defer conn.Close()
	handle(conn)
	target.mu.Lock()
	delete(target.conns, conn)
	target.mu.Unlock()
}

func (target *testTarget) close() {
	target.once.Do(func() {
		target.listener.Close()
		target.mu.Lock()
		target.closed = true
		for conn := range target.conns {
			conn.Close()
		}
		target.mu.Unlock()
		target.wait.Wait()
	})
}

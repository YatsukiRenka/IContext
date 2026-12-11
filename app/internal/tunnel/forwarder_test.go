package tunnel

import (
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

type testSessionSource struct {
	mu      sync.Mutex
	session *Session
	err     error
	calls   int
}

func (source *testSessionSource) Current() (*Session, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.calls++
	return source.session, source.err
}

func startForwarder(t *testing.T, source SessionSource) (*Forwarder, string) {
	t.Helper()
	forwarder, err := NewForwarder("echo", source)
	if err != nil {
		t.Fatal(err)
	}
	listener := listenLoopback(t)
	served := make(chan error, 1)
	go func() { served <- forwarder.Serve(listener) }()
	t.Cleanup(func() {
		forwarder.Close()
		if err := <-served; err != nil && err != net.ErrClosed {
			t.Errorf("forwarder Serve: %v", err)
		}
	})
	return forwarder, listener.Addr().String()
}

func dialLocal(t *testing.T, address string) *net.TCPConn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(time.Second))
	t.Cleanup(func() { conn.Close() })
	return conn.(*net.TCPConn)
}

func TestForwarderRoundTripHalfCloseAndSourceFailure(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	source := &testSessionSource{session: session}
	_, address := startForwarder(t, source)
	local := dialLocal(t, address)
	payload := []byte("local TCP through gateway")
	if _, err := local.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := local.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(local)
	if err != nil || !bytes.Equal(response, payload) {
		t.Fatalf("forwarded response=%q error=%v", response, err)
	}
	eventually(t, time.Second, func() bool { return session.Streams() == 0 })
	source.mu.Lock()
	source.err = errors.New("offline")
	source.mu.Unlock()
	failed := dialLocal(t, address)
	failed.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	assertClosedRead(t, failed)
	source.mu.Lock()
	calls := source.calls
	source.mu.Unlock()
	if calls != 2 {
		t.Fatalf("Current called %d times; want one per local connection", calls)
	}
}

func TestForwarderCloseReleasesStreamsAndKeepsSession(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	forwarder, address := startForwarder(t, &testSessionSource{session: session})
	local := dialLocal(t, address)
	roundTrip(t, local, []byte("active"))
	if err := forwarder.Close(); err != nil {
		t.Fatal(err)
	}
	assertClosedRead(t, local)
	if session.Streams() != 0 {
		t.Fatal("forwarder left a counted stream")
	}
	select {
	case <-session.Done():
		t.Fatal("forwarder closed its shared session")
	default:
	}
	roundTrip(t, openStream(t, session, "echo"), []byte("session still usable"))
}

func TestForwarderNilCurrentClosesLocalConnection(t *testing.T) {
	_, address := startForwarder(t, &testSessionSource{})
	local := dialLocal(t, address)
	local.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	assertClosedRead(t, local)
}

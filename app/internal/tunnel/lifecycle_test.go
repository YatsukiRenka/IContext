package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestClientListenerSeesShortSessionsWithoutPolling(t *testing.T) {
	changes := make(chan ClientSnapshot, 4)
	fixture := newFixture(t, nil, func(gateway *Gateway) {
		gateway.SetClientListener(func(client ClientSnapshot) { changes <- client })
	})
	session := fixture.dial(t)
	session.Close()
	fixture.gateway.Close()
	for _, connected := range []bool{true, false} {
		select {
		case client := <-changes:
			if client.Connected != connected || client.Name != "test-client" || client.Path != "relay" || client.RemoteAddr == "" {
				t.Fatalf("wrong client transition: %+v", client)
			}
		default:
			t.Fatalf("missing client transition connected=%t", connected)
		}
	}
}

func TestSlowHeaderTimeout(t *testing.T) {
	fixture := newFixture(t, nil, func(gateway *Gateway) { gateway.headerTimeout = 50 * time.Millisecond })
	session := fixture.rawSession(t)
	for _, partial := range [][]byte{nil, {5, 'e'}} {
		stream, err := session.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Write(partial); err != nil {
			t.Fatal(err)
		}
		stream.SetReadDeadline(time.Now().Add(time.Second))
		assertClosedRead(t, stream)
		stream.Close()
	}
	eventually(t, time.Second, func() bool { return fixture.snapshot(t).OpenStreams == 0 })
	if _, err := session.Ping(); err != nil {
		t.Fatalf("slow header closed unrelated session: %v", err)
	}
}

func TestSlowTLSHandshakeTimeout(t *testing.T) {
	fixture := newFixture(t, nil, func(gateway *Gateway) { gateway.handshakeTimeout = 50 * time.Millisecond })
	conn := dialLocal(t, fixture.address)
	assertClosedRead(t, conn)
	if len(fixture.gateway.Snapshot()) != 0 {
		t.Fatal("unverified connection entered client table")
	}
}

func TestStreamCloseUnblocksReadAndDecrementsOnce(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	stream := openStream(t, session, "echo")
	read := make(chan error, 1)
	go func() {
		var buffer [1]byte
		_, err := stream.Read(buffer[:])
		read <- err
	}()
	stream.Close()
	stream.Close()
	select {
	case err := <-read:
		if err == nil {
			t.Fatal("read succeeded after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock Read")
	}
	if session.Streams() != 0 {
		t.Fatal("closed stream is still counted")
	}
}

func TestStreamIdleTracksReadsAndWrites(t *testing.T) {
	send := make(chan struct{})
	target := startTarget(t, func(conn net.Conn) {
		<-send
		conn.Write([]byte("reply"))
		io.Copy(io.Discard, conn)
	})
	t.Cleanup(func() {
		select {
		case <-send:
		default:
			close(send)
		}
	})
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	stream := openStream(t, session, "echo").(*Stream)
	active := session.ActiveStreams()
	if len(active) != 1 || active[0] != stream {
		t.Fatal("ActiveStreams did not return current stream")
	}
	active[0] = nil
	if session.ActiveStreams()[0] != stream {
		t.Fatal("ActiveStreams returned mutable session slice")
	}
	eventually(t, time.Second, func() bool { return stream.Idle() >= 30*time.Millisecond })
	idle := stream.Idle()
	close(send)
	var response [5]byte
	if _, err := io.ReadFull(stream, response[:]); err != nil {
		t.Fatal(err)
	}
	if stream.Idle() >= idle {
		t.Fatal("read did not reset idle time")
	}
	eventually(t, time.Second, func() bool { return stream.Idle() >= 30*time.Millisecond })
	idle = stream.Idle()
	if _, err := stream.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if stream.Idle() >= idle {
		t.Fatal("write did not reset idle time")
	}
	if rtt, err := session.RTT(); err != nil || rtt < 0 {
		t.Fatalf("RTT = %v, %v", rtt, err)
	}
}

func TestDialContextCancelsUnresponsiveGateway(t *testing.T) {
	target := startTarget(t, func(conn net.Conn) { io.Copy(io.Discard, conn) })
	fixture := newFixture(t, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	session, err := Dial(ctx, target.address(), fixture.tlsConfig)
	if err == nil {
		session.Close()
		t.Fatal("Dial accepted non-TLS peer")
	}
	if time.Since(started) >= time.Second {
		t.Fatal("Dial ignored context deadline")
	}
}

func TestNoGoroutineLeakAfterClose(t *testing.T) {
	baseline := runtime.NumGoroutine()
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	for range 8 {
		roundTrip(t, openStream(t, session, "echo"), []byte("traffic"))
	}
	forwarder, address := startForwarder(t, &testSessionSource{session: session})
	local := dialLocal(t, address)
	roundTrip(t, local, []byte("forwarded"))
	raw := dialLocal(t, fixture.address)
	slowSession := fixture.rawSession(t)
	slow, err := slowSession.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Second, func() bool { return fixture.snapshot(t).OpenStreams == 10 })
	fixture.gateway.Close()
	forwarder.Close()
	session.Close()
	slowSession.Close()
	slow.Close()
	raw.Close()
	local.Close()
	target.close()
	if session.Streams() != 0 {
		t.Fatal("session retained streams after shutdown")
	}
	eventually(t, 2*time.Second, func() bool { return runtime.NumGoroutine() <= baseline+4 })
}

func TestRejectInvalidTargetsWithoutOpeningStreams(t *testing.T) {
	fixture := newFixture(t, nil, nil)
	session := fixture.dial(t)
	for _, target := range []string{"", strings.Repeat("x", 256), string([]byte{128})} {
		if _, err := session.Open(target); err == nil {
			t.Fatalf("invalid target %q accepted", target)
		}
	}
	if session.Streams() != 0 || fixture.snapshot(t).OpenStreams != 0 {
		t.Fatal("invalid target opened a stream")
	}
}

func TestCloseBeforeServeAndRepeatedClose(t *testing.T) {
	forwarder, err := NewForwarder("echo", &testSessionSource{})
	if err != nil {
		t.Fatal(err)
	}
	forwarder.Close()
	forwarder.Close()
	if err := forwarder.Serve(listenLoopback(t)); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Serve after Close = %v; want net.ErrClosed", err)
	}
}

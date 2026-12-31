package tunnel

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"icontext/internal/pki"
)

func TestEchoLargeRoundTripAndHalfClose(t *testing.T) {
	tail := []byte("response after request EOF")
	backendDone := make(chan error, 1)
	target := startTarget(t, func(conn net.Conn) {
		_, err := io.Copy(conn, conn)
		if err == nil {
			_, err = conn.Write(tail)
		}
		backendDone <- err
	})
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	stream := openStream(t, session, "echo")
	payload := bytes.Repeat([]byte("0123456789abcdef"), 8*1024*1024/16)
	written := make(chan error, 1)
	go func() {
		_, err := stream.Write(payload)
		if err == nil {
			err = stream.(closeWriter).CloseWrite()
		}
		written <- err
	}()
	response, err := io.ReadAll(stream)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if err := <-backendDone; err != nil {
		t.Fatal(err)
	}
	if len(response) != len(payload)+len(tail) || !bytes.Equal(response[:len(payload)], payload) || !bytes.Equal(response[len(payload):], tail) {
		t.Fatal("8 MB round trip or response after CloseWrite was truncated")
	}
	stream.Close()
	eventually(t, time.Second, func() bool { return fixture.snapshot(t).OpenStreams == 0 })
	state := fixture.snapshot(t)
	if state.BytesIn != uint64(len(payload)) || state.BytesOut != uint64(len(response)) {
		t.Fatalf("payload accounting: in=%d out=%d", state.BytesIn, state.BytesOut)
	}
}

func TestOpenStatusErrors(t *testing.T) {
	unreachable := listenLoopback(t)
	address := unreachable.Addr().String()
	unreachable.Close()
	fixture := newFixture(t, map[string]string{"broken": address}, nil)
	session := fixture.dial(t)
	for _, test := range []struct {
		target string
		status byte
	}{{"unknown", StatusUnknownTarget}, {"broken", StatusDialFailed}, {address, StatusUnknownTarget}} {
		_, err := session.Open(test.target)
		var status *OpenError
		if !errors.As(err, &status) || status.Status != test.status || status.Target != test.target {
			t.Fatalf("Open(%q) error = %v; want typed status %d", test.target, err, test.status)
		}
	}
	if session.Streams() != 0 {
		t.Fatal("rejected streams remain counted")
	}
	if _, err := session.RTT(); err != nil {
		t.Fatalf("status error closed shared session: %v", err)
	}
}

func TestRejectUnauthorizedClients(t *testing.T) {
	for _, name := range []string{"foreign-ca", "disabled", "unregistered"} {
		t.Run(name, func(t *testing.T) { rejectClient(t, name) })
	}
}

func rejectClient(t *testing.T, kind string) {
	t.Helper()
	fixture := newFixture(t, nil, nil)
	config := fixture.tlsConfig
	switch kind {
	case "disabled":
		if err := fixture.clients.Disable(fixture.fingerprint); err != nil {
			t.Fatal(err)
		}
	case "foreign-ca":
		ca, err := pki.NewCA()
		if err != nil {
			t.Fatal(err)
		}
		client, err := pki.NewClient(ca, "foreign")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.clients.Add("foreign", pki.Fingerprint(client.Certificate)); err != nil {
			t.Fatal(err)
		}
		config = clientConfig(t, fixture.ca, client)
		config.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &config.Certificates[0], nil }
	case "unregistered":
		client, err := pki.NewClient(fixture.ca, "unregistered")
		if err != nil {
			t.Fatal(err)
		}
		config = clientConfig(t, fixture.ca, client)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	session, err := Dial(ctx, fixture.address, config)
	if err == nil {
		session.Close()
		t.Fatal("unauthorized client connected")
	}
	if len(fixture.gateway.Snapshot()) != 0 {
		t.Fatal("rejected client entered live session table")
	}
}

func TestRegistryRevocationClosesAllSessions(t *testing.T) {
	for _, action := range []string{"disable", "remove"} {
		t.Run(action, func(t *testing.T) { revokeConnectedClient(t, action) })
	}
}

func revokeConnectedClient(t *testing.T, action string) {
	t.Helper()
	backendDone := make(chan struct{}, 2)
	target := startTarget(t, func(conn net.Conn) {
		echo(conn)
		backendDone <- struct{}{}
	})
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	sessions := []*Session{fixture.dial(t), fixture.dial(t)}
	streams := []net.Conn{openStream(t, sessions[0], "echo"), openStream(t, sessions[1], "echo")}
	if state := fixture.snapshot(t); !state.Connected || state.OpenStreams != 2 {
		t.Fatalf("before revoke: %+v", state)
	}
	deadline := time.Now().Add(time.Second)
	var err error
	if action == "disable" {
		err = fixture.clients.Disable(fixture.fingerprint)
	} else {
		err = fixture.clients.Remove(fixture.fingerprint)
	}
	if err != nil {
		t.Fatal(err)
	}
	for index, session := range sessions {
		waitClosedBy(t, session.Done(), deadline)
		if session.Streams() != 0 {
			t.Fatal("revoked session still counts streams")
		}
		streams[index].SetReadDeadline(deadline)
		assertClosedRead(t, streams[index])
		waitClosedBy(t, backendDone, deadline)
	}
	eventually(t, time.Until(deadline), func() bool {
		state := fixture.snapshot(t)
		return !state.Connected && state.OpenStreams == 0
	})
}

func waitClosedBy(t *testing.T, channel <-chan struct{}, deadline time.Time) {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-channel:
	case <-timer.C:
		t.Fatal("connection did not close within 1 s")
	}
}

func assertClosedRead(t *testing.T, conn net.Conn) {
	t.Helper()
	var buffer [1]byte
	_, err := conn.Read(buffer[:])
	if err == nil {
		t.Fatal("closed connection accepted a read")
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("connection hung until read deadline: %v", err)
	}
}

func TestHundredConcurrentStreams(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	ready := make(chan error, 100)
	results := make(chan error, 100)
	release := make(chan struct{})
	for index := range 100 {
		go concurrentRoundTrip(session, index, ready, results, release)
	}
	var firstError error
	for range 100 {
		if err := <-ready; err != nil {
			firstError = err
		}
	}
	count, serverCount := session.Streams(), fixture.snapshot(t).OpenStreams
	close(release)
	for range 100 {
		if err := <-results; err != nil {
			firstError = err
		}
	}
	if firstError != nil {
		t.Fatal(firstError)
	}
	if count != 100 || serverCount != 100 {
		t.Fatalf("concurrent open counts: client=%d server=%d", count, serverCount)
	}
	eventually(t, time.Second, func() bool { return session.Streams() == 0 && fixture.snapshot(t).OpenStreams == 0 })
	state := fixture.snapshot(t)
	if state.BytesIn != 1000 || state.BytesOut != 1000 {
		t.Fatalf("aggregate payload totals: in=%d out=%d; want 1000", state.BytesIn, state.BytesOut)
	}
}

func concurrentRoundTrip(session *Session, index int, ready, results chan<- error, release <-chan struct{}) {
	stream, err := session.Open("echo")
	ready <- err
	if err != nil {
		results <- err
		return
	}
	defer stream.Close()
	<-release
	stream.SetDeadline(time.Now().Add(5 * time.Second))
	payload := []byte(fmt.Sprintf("stream-%03d", index))
	if _, err := stream.Write(payload); err != nil {
		results <- err
		return
	}
	if err := stream.(closeWriter).CloseWrite(); err != nil {
		results <- err
		return
	}
	response, err := io.ReadAll(stream)
	if err == nil && !bytes.Equal(response, payload) {
		err = fmt.Errorf("stream %d: response mismatch", index)
	}
	results <- err
}

func TestSnapshotTrafficAndCleanup(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	first, second := openStream(t, session, "echo"), openStream(t, session, "echo")
	before := fixture.snapshot(t)
	if !before.Connected || before.OpenStreams != 2 || before.Path != "relay" || before.RemoteAddr == "" || before.LastSeen.IsZero() {
		t.Fatalf("initial snapshot: %+v", before)
	}
	eventually(t, time.Second, func() bool { return time.Now().UTC().After(before.LastSeen) })
	payload := []byte("count payload in both directions")
	roundTrip(t, first, payload)
	roundTrip(t, second, payload)
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return state.BytesIn == uint64(2*len(payload)) && state.BytesOut == uint64(2*len(payload))
	})
	copy := fixture.gateway.Snapshot()
	copy[0].Name = "changed copy"
	copy[0].BytesIn = 0
	state := fixture.snapshot(t)
	if state.Name != "test-client" || state.BytesIn == 0 || !state.LastSeen.After(before.LastSeen) {
		t.Fatalf("snapshot was mutable or last seen did not advance: %+v", state)
	}
	first.Close()
	second.Close()
	eventually(t, time.Second, func() bool { return session.Streams() == 0 && fixture.snapshot(t).OpenStreams == 0 })
	if !fixture.snapshot(t).Connected {
		t.Fatal("closing streams marked a live session disconnected")
	}
	session.Close()
	eventually(t, time.Second, func() bool { return !fixture.snapshot(t).Connected })
	if after := fixture.snapshot(t); after.BytesIn != state.BytesIn || after.BytesOut != state.BytesOut {
		t.Fatal("disconnect discarded cumulative payload counters")
	}
}

func roundTrip(t *testing.T, conn net.Conn, payload []byte) {
	t.Helper()
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}
	response := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, response); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(response, payload) {
		t.Fatal("echo mismatch")
	}
}

func TestRemotePath(t *testing.T) {
	for _, test := range []struct {
		ip   string
		path string
	}{{"127.0.0.1", "relay"}, {"::1", "relay"}, {"192.168.1.10", "lan"}, {"2001:db8::1", "lan"}} {
		address := &net.TCPAddr{IP: net.ParseIP(test.ip), Port: 27200}
		if path := remotePath(address); path != test.path {
			t.Fatalf("remotePath(%s) = %q; want %q", test.ip, path, test.path)
		}
	}
}

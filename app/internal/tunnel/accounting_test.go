package tunnel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"icontext/internal/pki"
)

func TestPayloadAccountingDoesNotAcquireGatewayLock(t *testing.T) {
	fixture := newFixture(t, nil, nil)
	clientConn, serverConn := net.Pipe()
	clientMux, err := yamux.Client(clientConn, muxConfig())
	if err != nil {
		t.Fatal(err)
	}
	serverMux, err := yamux.Server(serverConn, muxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer clientMux.Close()
	defer serverMux.Close()

	accepted := make(chan *yamux.Stream, 1)
	go func() {
		stream, err := serverMux.AcceptStream()
		if err == nil {
			accepted <- stream
		}
	}()
	clientStream, err := clientMux.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	defer clientStream.Close()
	var serverStream *yamux.Stream
	select {
	case serverStream = <-accepted:
	case <-time.After(time.Second):
		t.Fatal("yamux stream accept timed out")
	}
	defer serverStream.Close()

	activity := &clientActivity{fingerprint: fixture.fingerprint}
	metered := &meteredStream{Stream: serverStream, activity: activity}
	payload := []byte("lock-free-accounting")

	fixture.gateway.mu.Lock()
	done := make(chan error, 1)
	go func() {
		if _, err := clientStream.Write(payload); err != nil {
			done <- err
			return
		}
		reply := make([]byte, len(payload))
		_, err := io.ReadFull(clientStream, reply)
		if err == nil && !bytes.Equal(reply, payload) {
			err = io.ErrUnexpectedEOF
		}
		done <- err
	}()
	buffer := make([]byte, len(payload))
	n, err := io.ReadFull(metered, buffer)
	if err != nil || n != len(payload) {
		fixture.gateway.mu.Unlock()
		t.Fatalf("metered read failed: n=%d err=%v", n, err)
	}
	if _, err := metered.Write(buffer); err != nil {
		fixture.gateway.mu.Unlock()
		t.Fatalf("metered write failed: %v", err)
	}
	activity.recordTraffic(true, 0)
	activity.recordTraffic(false, -1)
	fixture.gateway.mu.Unlock()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if activity.bytesIn.Load() != uint64(len(payload)) || activity.bytesOut.Load() != uint64(len(payload)) {
		t.Fatalf("counters = in:%d out:%d; want %d", activity.bytesIn.Load(), activity.bytesOut.Load(), len(payload))
	}
	if activity.lastSeenNS.Load() == 0 {
		t.Fatal("lastSeenNS was not updated")
	}
}

func TestPartialTransferCountsPositiveBytes(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	clientMux, err := yamux.Client(clientConn, muxConfig())
	if err != nil {
		t.Fatal(err)
	}
	serverMux, err := yamux.Server(serverConn, muxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer serverMux.Close()

	accepted := make(chan *yamux.Stream, 1)
	go func() {
		stream, err := serverMux.AcceptStream()
		if err == nil {
			accepted <- stream
		}
	}()
	clientStream, err := clientMux.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	serverStream := <-accepted
	activity := &clientActivity{fingerprint: "fp"}
	metered := &meteredStream{Stream: serverStream, activity: activity}

	go func() {
		_, _ = clientStream.Write([]byte("partial"))
		clientStream.Close()
		clientMux.Close()
	}()
	buffer := make([]byte, 64)
	n, err := metered.Read(buffer)
	if n != len("partial") {
		t.Fatalf("read n=%d err=%v; want %d", n, err, len("partial"))
	}
	// Drain until EOF to observe partial read paired with error if any.
	for err == nil {
		_, err = metered.Read(buffer)
	}
	if activity.bytesIn.Load() != uint64(len("partial")) {
		t.Fatalf("bytesIn = %d; want %d", activity.bytesIn.Load(), len("partial"))
	}
	serverStream.Close()
	n, err = metered.Write([]byte("after-close"))
	if n != 0 || err == nil || activity.bytesOut.Load() != 0 {
		t.Fatalf("closed write = n:%d err:%v bytesOut:%d; want 0, err, 0", n, err, activity.bytesOut.Load())
	}
}

func TestConcurrentSessionsSnapshotsAndReconnectTotals(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	first := fixture.dial(t)
	second := fixture.dial(t)
	payload := bytes.Repeat([]byte("abcd"), 64)
	const iterations = 40

	stopSnapshots := make(chan struct{})
	snapshotErr := make(chan error, 1)
	var readerWait sync.WaitGroup
	readerWait.Go(func() {
		var prev ClientSnapshot
		for {
			select {
			case <-stopSnapshots:
				return
			default:
			}
			snaps := fixture.gateway.Snapshot()
			if len(snaps) == 0 {
				continue
			}
			cur := snaps[0]
			if cur.BytesIn < prev.BytesIn || cur.BytesOut < prev.BytesOut || cur.LastSeen.Before(prev.LastSeen) {
				select {
				case snapshotErr <- io.ErrShortWrite:
				default:
				}
				return
			}
			prev = cur
		}
	})

	var work sync.WaitGroup
	work.Add(2)
	sendBatch := func(session *Session) {
		defer work.Done()
		stream := openStream(t, session, "echo")
		for range iterations {
			roundTrip(t, stream, payload)
		}
		stream.Close()
	}
	go sendBatch(first)
	go sendBatch(second)
	work.Wait()
	close(stopSnapshots)
	readerWait.Wait()
	select {
	case err := <-snapshotErr:
		t.Fatalf("snapshot moved backwards: %v", err)
	default:
	}

	want := uint64(2 * iterations * len(payload))
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return state.BytesIn == want && state.BytesOut == want
	})
	first.Close()
	second.Close()
	eventually(t, time.Second, func() bool { return !fixture.snapshot(t).Connected })
	reconnected := fixture.dial(t)
	stream := openStream(t, reconnected, "echo")
	extra := []byte("reconnect")
	roundTrip(t, stream, extra)
	stream.Close()
	reconnected.Close()
	want += uint64(len(extra))
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return !state.Connected && state.BytesIn == want && state.BytesOut == want
	})
}

func TestRevokedSessionStaysClosedAfterReenable(t *testing.T) {
	var backends atomic.Int32
	target := startTarget(t, func(conn net.Conn) {
		backends.Add(1)
		defer backends.Add(-1)
		echo(conn)
	})
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session := fixture.dial(t)
	var internal *gatewaySession
	fixture.gateway.mu.Lock()
	for candidate := range fixture.gateway.sessions[fixture.fingerprint] {
		internal = candidate
	}
	fixture.gateway.mu.Unlock()
	if internal == nil {
		t.Fatal("missing internal gateway session")
	}

	var stopAdmission atomic.Bool
	var racers sync.WaitGroup
	racers.Add(4)
	for range 4 {
		go func() {
			defer racers.Done()
			for !stopAdmission.Load() {
				stream, err := session.Open("echo")
				if err == nil {
					stream.Close()
				}
			}
		}()
	}
	if err := fixture.clients.Disable(fixture.fingerprint); err != nil {
		t.Fatal(err)
	}
	stopAdmission.Store(true)
	racers.Wait()

	waitClosedBy(t, session.Done(), time.Now().Add(time.Second))
	if err := fixture.clients.Enable(fixture.fingerprint); err != nil {
		t.Fatal(err)
	}
	if fixture.gateway.beginStream(internal) {
		t.Fatal("revoked session admitted a stream after re-enable")
	}
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return !state.Connected && state.OpenStreams == 0 && backends.Load() == 0
	})
}

func TestRevocationDoesNotWaitForRegistryFlushAndListenerOutsideLock(t *testing.T) {
	target := startTarget(t, echo)
	var listenerSawUnlocked atomic.Bool
	var gatewayRef *Gateway
	fixture := newFixture(t, map[string]string{"echo": target.address()}, func(gateway *Gateway) {
		gatewayRef = gateway
		gateway.SetClientListener(func(ClientSnapshot) {
			if gatewayRef.mu.TryLock() {
				listenerSawUnlocked.Store(true)
				gatewayRef.mu.Unlock()
			}
		})
	})
	session := fixture.dial(t)
	if !listenerSawUnlocked.Load() {
		t.Fatal("client listener invoked while gateway.mu was held")
	}
	stream := openStream(t, session, "echo")
	roundTrip(t, stream, []byte("ping"))
	if err := fixture.clients.TouchLastSeen(fixture.fingerprint, time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := fixture.clients.Disable(fixture.fingerprint); err != nil {
		t.Fatal(err)
	}
	select {
	case <-session.Done():
	case <-ctx.Done():
		t.Fatal("revocation blocked")
	}
}

func TestRevocationAndTrafficDoNotWaitForBlockedFlushLastSeen(t *testing.T) {
	target := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"echo": target.address()}, nil)
	session1 := fixture.dial(t)

	client2, err := pki.NewClient(fixture.ca, "second")
	if err != nil {
		t.Fatal(err)
	}
	fp2 := pki.Fingerprint(client2.Certificate)
	if _, err := fixture.clients.Add("second", fp2); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	session2, err := Dial(ctx2, fixture.address, clientConfig(t, fixture.ca, client2))
	if err != nil {
		t.Fatal(err)
	}
	defer session2.Close()

	var internal1 *gatewaySession
	fixture.gateway.mu.Lock()
	for candidate := range fixture.gateway.sessions[fixture.fingerprint] {
		internal1 = candidate
	}
	fixture.gateway.mu.Unlock()
	if internal1 == nil {
		t.Fatal("missing internal gateway session")
	}

	// Mark client 1 disabled in registry while keeping session1 attached until we trigger registryChanged.
	fixture.clients.SetChangeListener(nil)
	if err := fixture.clients.Disable(fixture.fingerprint); err != nil {
		t.Fatal(err)
	}
	fixture.clients.SetChangeListener(fixture.gateway.registryChanged)

	now := time.Now().UTC().Truncate(time.Second)
	if err := fixture.clients.TouchLastSeen(fp2, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	flushEntered := make(chan struct{})
	flushRelease := make(chan struct{})
	flushErr := make(chan error, 1)
	var releaseOnce sync.Once
	releaseFlush := func() { releaseOnce.Do(func() { close(flushRelease) }) }
	fixture.clients.SetWriteHook(func(next func() error) error {
		close(flushEntered)
		<-flushRelease
		return next()
	})
	// LIFO order: releaseFlush unblocks FlushLastSeen before SetWriteHook(nil) takes writeMu.
	defer fixture.clients.SetWriteHook(nil)
	defer releaseFlush()

	go func() { flushErr <- fixture.clients.FlushLastSeen() }()
	select {
	case <-flushEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("FlushLastSeen did not enter blocked write")
	}

	// While FlushLastSeen is blocked holding writeMu, traffic, TouchLastSeen, and revocation must all finish.
	opsCtx, opsCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer opsCancel()
	opsErr := make(chan error, 1)
	go func() {
		opsErr <- func() error {
			stream2, err := session2.OpenContext(opsCtx, "echo")
			if err != nil {
				return fmt.Errorf("open stream2: %w", err)
			}
			defer stream2.Close()
			if deadline, ok := opsCtx.Deadline(); ok {
				if err := stream2.SetDeadline(deadline); err != nil {
					return fmt.Errorf("set stream2 deadline: %w", err)
				}
			}
			payload := []byte("while-flushing")
			if _, err := stream2.Write(payload); err != nil {
				return fmt.Errorf("write stream2: %w", err)
			}
			reply := make([]byte, len(payload))
			if _, err := io.ReadFull(stream2, reply); err != nil {
				return fmt.Errorf("read stream2: %w", err)
			}
			if !bytes.Equal(reply, payload) {
				return errors.New("stream2 echo mismatch")
			}
			if err := fixture.clients.TouchLastSeen(fp2, now.Add(2*time.Minute)); err != nil {
				return fmt.Errorf("TouchLastSeen blocked or failed: %w", err)
			}
			fixture.gateway.registryChanged(fixture.fingerprint)
			select {
			case <-session1.Done():
			case <-opsCtx.Done():
				return errors.New("session1 did not close while flush was blocked")
			}
			if fixture.gateway.beginStream(internal1) {
				return errors.New("revoked session admitted a stream while flush was blocked")
			}
			return nil
		}()
	}()
	select {
	case err := <-opsErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-opsCtx.Done():
		t.Fatal("traffic, TouchLastSeen, or revocation blocked on FlushLastSeen")
	}

	releaseFlush()
	select {
	case err := <-flushErr:
		if err != nil {
			t.Fatalf("FlushLastSeen failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FlushLastSeen did not finish after release")
	}
}

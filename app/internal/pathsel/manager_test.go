package pathsel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"icontext/internal/tunnel"
)

func TestLANAvailableAtStart(t *testing.T) {
	identity := newIdentity(t)
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lan.address}, RelayAddress: unusedAddress(t),
	})
	session := waitPath(t, manager, PathLAN)
	roundTrip(t, openStream(t, session), "lan:")
	status := manager.Status()
	if status.Address != lan.address || status.LastError != "" || status.ChangedAt.IsZero() || status.RTT < 0 {
		t.Fatalf("LAN status = %+v", status)
	}
}

func TestRelayUpgradePreservesTrafficAndDrainsIdleStreams(t *testing.T) {
	identity := newIdentity(t)
	clock := newFakeClock()
	changes := newFakeNetworkSource(t)
	lanAddress := unusedAddress(t)
	relay := startGateway(t, identity, "", echoTarget(t, "relay:"))
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lanAddress}, RelayAddress: relay.address,
		NetworkChanges: changes.Changes(), Clock: clock,
	})
	oldSession := waitPath(t, manager, PathRelay)
	oldChangedAt := manager.Status().ChangedAt
	active := openStream(t, oldSession)
	idle := openStream(t, oldSession)
	roundTrip(t, active, "relay:")
	clock.recordTraffic(active)
	roundTrip(t, idle, "relay:")
	clock.recordTraffic(idle)
	lan := startGateway(t, identity, lanAddress, echoTarget(t, "lan:"))
	clock.advance(time.Second)
	changes.signal()
	newSession := waitPath(t, manager, PathLAN)
	if newSession == oldSession || manager.Status().Address != lan.address {
		t.Fatal("LAN upgrade did not replace current session")
	}
	if !manager.Status().ChangedAt.After(oldChangedAt) {
		t.Fatal("upgrade did not update ChangedAt")
	}
	roundTrip(t, openStream(t, newSession), "lan:")
	eventually(t, time.Second, func() bool { return clock.hasTicker(drainInterval) })
	clock.advance(3 * time.Second)
	roundTrip(t, active, "relay:")
	clock.recordTraffic(active)
	clock.advance(time.Second)
	eventually(t, time.Second, func() bool { return oldSession.Streams() == 1 })
	if !alive(oldSession) {
		t.Fatal("upgrade cut active relay session")
	}
	if _, err := idle.Write([]byte("closed")); err == nil {
		t.Fatal("idle relay stream stayed open after 5 seconds")
	}
	roundTrip(t, active, "relay:")
	clock.recordTraffic(active)
	for range 2 {
		clock.advance(4 * time.Second)
		roundTrip(t, active, "relay:")
		clock.recordTraffic(active)
	}
	clock.advance(4 * time.Second)
	if !alive(oldSession) || oldSession.Streams() != 1 {
		t.Fatal("relay traffic was cut before 5 seconds idle")
	}
	clock.advance(time.Second)
	eventually(t, time.Second, func() bool { return !alive(oldSession) })
	if oldSession.Streams() != 0 {
		t.Fatal("old relay retained idle stream")
	}
	if _, err := active.Write([]byte("closed")); err == nil {
		t.Fatal("active relay stream stayed open after becoming idle")
	}
	roundTrip(t, openStream(t, newSession), "lan:")
}

func TestLANDeathFailsOverWithinTwoSeconds(t *testing.T) {
	identity := newIdentity(t)
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	relay := startGateway(t, identity, "", echoTarget(t, "relay:"))
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lan.address}, RelayAddress: relay.address,
	})
	session := waitPath(t, manager, PathLAN)
	roundTrip(t, openStream(t, session), "lan:")
	started := time.Now()
	lan.Close()
	fallback := waitPath(t, manager, PathRelay)
	roundTrip(t, openStream(t, fallback), "relay:")
	if time.Since(started) >= 2*time.Second {
		t.Fatal("LAN death failover took at least 2 seconds")
	}
}

func TestImpostorCARejectedAndAddressReported(t *testing.T) {
	identity := newIdentity(t)
	impostor := startGateway(t, newIdentity(t), "", echoTarget(t, "impostor:"))
	relay := startGateway(t, identity, "", echoTarget(t, "relay:"))
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{impostor.address}, RelayAddress: relay.address,
	})
	session := waitPath(t, manager, PathRelay)
	roundTrip(t, openStream(t, session), "relay:")
	if !strings.Contains(manager.Status().LastError, impostor.address) {
		t.Fatalf("impostor address absent from last error: %s", manager.Status().LastError)
	}
	if len(impostor.Snapshot()) != 0 {
		t.Fatal("untrusted gateway authenticated client")
	}
}

func TestBothDownCurrentReturnsQuickly(t *testing.T) {
	identity := newIdentity(t)
	lanAddress, relayAddress := unusedAddress(t), unusedAddress(t)
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lanAddress}, RelayAddress: relayAddress,
	})
	assertOfflineQuickly(t, manager)
	eventually(t, 2*time.Second, func() bool { return strings.Contains(manager.Status().LastError, relayAddress) })
	status := manager.Status()
	if status.Path != PathOffline || status.Address != "" || !strings.Contains(status.LastError, lanAddress) {
		t.Fatalf("offline status = %+v", status)
	}
	assertOfflineQuickly(t, manager)
}

func assertOfflineQuickly(t *testing.T, manager *Manager) {
	t.Helper()
	started := time.Now()
	if session, err := manager.Current(); session != nil || !errors.Is(err, ErrOffline) {
		t.Fatalf("Current offline = %v, %v", session, err)
	}
	if time.Since(started) >= time.Second {
		t.Fatal("offline Current took at least 1 second")
	}
}

func TestSlowLANHandshakeLosesToRelay(t *testing.T) {
	identity := newIdentity(t)
	clock := newFakeClock()
	clientHello := make(chan struct{})
	slow := startTCPServer(t, func(conn net.Conn) {
		var firstByte [1]byte
		if _, err := io.ReadFull(conn, firstByte[:]); err != nil {
			return
		}
		close(clientHello)
		io.Copy(io.Discard, conn)
	})
	relay := startGateway(t, identity, "", echoTarget(t, "relay:"))
	canceled := make(chan struct{})
	dial := func(ctx context.Context, address string, config *tls.Config) (*tunnel.Session, error) {
		if address != slow {
			return tunnel.Dial(ctx, address, config)
		}
		session, err := tunnel.Dial(ctx, address, config)
		if ctx.Err() != nil {
			close(canceled)
		}
		return session, err
	}
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{slow}, RelayAddress: relay.address, Clock: clock, Dial: dial,
	})
	select {
	case <-clientHello:
	case <-time.After(time.Second):
		t.Fatal("slow candidate never received TLS handshake")
	}
	clock.advance(499 * time.Millisecond)
	assertOfflineQuickly(t, manager)
	clock.advance(time.Millisecond)
	session := waitPath(t, manager, PathRelay)
	roundTrip(t, openStream(t, session), "relay:")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("500 ms LAN budget did not cancel slow handshake")
	}
	if !strings.Contains(manager.Status().LastError, slow) {
		t.Fatalf("slow candidate address absent from last error: %s", manager.Status().LastError)
	}
}

func TestParallelLANFirstVerifiedWinsAndCancelsLosers(t *testing.T) {
	identity := newIdentity(t)
	slow := startTCPServer(t, func(conn net.Conn) { io.Copy(io.Discard, conn) })
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	canceled := make(chan struct{})
	dial := func(ctx context.Context, address string, config *tls.Config) (*tunnel.Session, error) {
		session, err := tunnel.Dial(ctx, address, config)
		if address == slow && ctx.Err() != nil {
			close(canceled)
		}
		return session, err
	}
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{slow, lan.address},
		RelayAddress: unusedAddress(t), Dial: dial,
	})
	session := waitPath(t, manager, PathLAN)
	roundTrip(t, openStream(t, session), "lan:")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("winning LAN candidate did not cancel loser")
	}
}

func TestDiscoveryAndManualCandidatesAreCombined(t *testing.T) {
	identity := newIdentity(t)
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	var calls atomic.Int32
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{unusedAddress(t)}, RelayAddress: unusedAddress(t),
		Discover: func(context.Context) []netip.AddrPort {
			address := netip.MustParseAddrPort(lan.address)
			return []netip.AddrPort{address, address}
		},
		Dial: func(ctx context.Context, address string, config *tls.Config) (*tunnel.Session, error) {
			if address == lan.address {
				calls.Add(1)
			}
			return tunnel.Dial(ctx, address, config)
		},
	})
	roundTrip(t, openStream(t, waitPath(t, manager, PathLAN)), "lan:")
	if calls.Load() != 1 {
		t.Fatalf("discovered duplicate dialed %d times", calls.Load())
	}
}

func TestHealthyLANSurvivesReevaluation(t *testing.T) {
	identity := newIdentity(t)
	clock := newFakeClock()
	changes := newFakeNetworkSource(t)
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	var calls atomic.Int32
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lan.address}, RelayAddress: unusedAddress(t),
		NetworkChanges: changes.Changes(), Clock: clock,
		Dial: func(ctx context.Context, address string, config *tls.Config) (*tunnel.Session, error) {
			calls.Add(1)
			return tunnel.Dial(ctx, address, config)
		},
	})
	session := waitPath(t, manager, PathLAN)
	before := manager.Status()
	changes.signal()
	clock.advance(30 * time.Second)
	roundTrip(t, openStream(t, session), "lan:")
	after := manager.Status()
	if calls.Load() != 1 || after.Path != PathLAN || after.ChangedAt != before.ChangedAt {
		t.Fatalf("healthy LAN changed: calls=%d, before=%+v, after=%+v", calls.Load(), before, after)
	}
}

func TestPeriodicReevaluationAfterThirtySeconds(t *testing.T) {
	identity := newIdentity(t)
	clock := newFakeClock()
	lanAddress, relayAddress := unusedAddress(t), unusedAddress(t)
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{lanAddress}, RelayAddress: relayAddress, Clock: clock,
	})
	eventually(t, 2*time.Second, func() bool { return strings.Contains(manager.Status().LastError, relayAddress) })
	startGateway(t, identity, lanAddress, echoTarget(t, "lan:"))
	clock.advance(29 * time.Second)
	assertOfflineQuickly(t, manager)
	clock.advance(time.Second)
	roundTrip(t, openStream(t, waitPath(t, manager, PathLAN)), "lan:")
}

func TestCloseCancelsInFlightDials(t *testing.T) {
	identity := newIdentity(t)
	slow := startTCPServer(t, func(conn net.Conn) { io.Copy(io.Discard, conn) })
	entered := make(chan struct{})
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, ManualLANAddresses: []string{slow}, RelayAddress: unusedAddress(t),
		Dial: func(ctx context.Context, address string, config *tls.Config) (*tunnel.Session, error) {
			close(entered)
			return tunnel.Dial(ctx, address, config)
		},
	})
	<-entered
	closed := make(chan struct{})
	go func() {
		manager.Close()
		manager.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel in-flight dial")
	}
	if _, err := manager.Current(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Current after Close = %v", err)
	}
}

func TestNetworkChangeDuringSelectionIsReevaluated(t *testing.T) {
	identity := newIdentity(t)
	changes := newFakeNetworkSource(t)
	relay := startGateway(t, identity, "", echoTarget(t, "relay:"))
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	var probes atomic.Int32
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, RelayAddress: relay.address, NetworkChanges: changes.Changes(),
		Discover: func(ctx context.Context) []netip.AddrPort {
			if probes.Add(1) == 1 {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return nil
			}
			return []netip.AddrPort{netip.MustParseAddrPort(lan.address)}
		},
	})
	<-entered
	changes.signal()
	eventually(t, time.Second, func() bool { return len(changes.changes) == 0 })
	releaseOnce.Do(func() { close(release) })
	roundTrip(t, openStream(t, waitPath(t, manager, PathLAN)), "lan:")
	if probes.Load() != 2 {
		t.Fatalf("network change caused %d probes; want 2", probes.Load())
	}
}

func TestManagerRejectsUnverifiedTLS(t *testing.T) {
	for _, config := range []*tls.Config{nil, {}, {InsecureSkipVerify: true}} {
		if manager, err := NewManager(context.Background(), Options{TLSConfig: config}); err == nil {
			manager.Close()
			t.Fatal("unverified TLS configuration accepted")
		}
	}
}

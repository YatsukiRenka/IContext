package pathsel

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"icontext/internal/discovery"
)

func TestUDPDiscoveryFeedsVerifiedLANSelection(t *testing.T) {
	identity := newIdentity(t)
	lan := startGateway(t, identity, "", echoTarget(t, "lan:"))
	const serverID = "0123456789abcdef"
	port := netip.MustParseAddrPort(lan.address).Port()
	responder, err := discovery.NewResponder(serverID, int(port), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { responder.Close() })
	manager := startManager(t, Options{
		TLSConfig: identity.tlsConfig, RelayAddress: unusedAddress(t),
		Discover: func(ctx context.Context) []netip.AddrPort {
			return discovery.Probe(ctx, serverID, int(responder.Addr().Port()), time.Second, discovery.WithTargets(responder.Addr()))
		},
	})
	session := waitPath(t, manager, PathLAN)
	roundTrip(t, openStream(t, session), "lan:")
	if manager.Status().Address != lan.address {
		t.Fatalf("discovery selected %s; want %s", manager.Status().Address, lan.address)
	}
}

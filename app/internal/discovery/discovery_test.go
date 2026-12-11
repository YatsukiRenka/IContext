package discovery

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

const testServerID = "0123456789abcdef"

func TestProbeFindsMatchingReply(t *testing.T) {
	responder := startResponder(t)
	results := Probe(context.Background(), testServerID, int(responder.Addr().Port()), 100*time.Millisecond, WithTargets(responder.Addr()))
	want := netip.MustParseAddrPort("127.0.0.1:27200")
	if len(results) != 1 || results[0] != want {
		t.Fatalf("Probe = %v; want [%v]", results, want)
	}
}

func TestWrongIDGetsNoReply(t *testing.T) {
	responder := startResponder(t)
	results := Probe(context.Background(), "fedcba9876543210", int(responder.Addr().Port()), 100*time.Millisecond, WithTargets(responder.Addr()))
	if len(results) != 0 {
		t.Fatalf("wrong server ID returned %v", results)
	}
}

func TestGarbageAndOversizedPacketsAreIgnored(t *testing.T) {
	responder := startResponder(t)
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	packets := [][]byte{
		{}, {0xff, 0x00, 0x80}, []byte("garbage"),
		[]byte(request(testServerID) + " extra"),
		[]byte("ICONTEXT-DISCOVER v2 " + testServerID),
		append([]byte(request(testServerID)), bytes.Repeat([]byte("x"), 60000)...),
	}
	for _, packet := range packets {
		if _, err := conn.WriteToUDPAddrPort(packet, responder.Addr()); err != nil {
			t.Fatal(err)
		}
	}
	conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	var buffer [256]byte
	if n, _, err := conn.ReadFromUDPAddrPort(buffer[:]); err == nil {
		t.Fatalf("garbage got response %q", buffer[:n])
	}
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.WriteToUDPAddrPort([]byte(request(testServerID)), responder.Addr()); err != nil {
		t.Fatal(err)
	}
	n, _, err := conn.ReadFromUDPAddrPort(buffer[:])
	if err != nil || string(buffer[:n]) != reply(testServerID, 27200) {
		t.Fatalf("responder after garbage = %q, %v", buffer[:n], err)
	}
}

func TestProbeDeduplicatesReplies(t *testing.T) {
	responder := startResponder(t)
	results := Probe(context.Background(), testServerID, int(responder.Addr().Port()), 100*time.Millisecond,
		WithTargets(responder.Addr(), responder.Addr(), responder.Addr()))
	if len(results) != 1 {
		t.Fatalf("duplicate replies returned %v", results)
	}
}

func TestCloseStopsResponder(t *testing.T) {
	responder := startResponder(t)
	address := responder.Addr()
	closed := make(chan struct{})
	go func() {
		responder.Close()
		responder.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not stop responder")
	}
	replacement, err := NewResponder("fedcba9876543210", 27200, address.String())
	if err != nil {
		t.Fatalf("Close did not release UDP socket: %v", err)
	}
	defer replacement.Close()
	results := Probe(context.Background(), testServerID, int(address.Port()), 50*time.Millisecond, WithTargets(address))
	if len(results) != 0 {
		t.Fatalf("closed responder answered: %v", results)
	}
}

func TestProbeIgnoresInvalidReplies(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	served := make(chan struct{})
	go func() {
		defer close(served)
		var packet [256]byte
		conn.SetReadDeadline(time.Now().Add(time.Second))
		_, source, err := conn.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			return
		}
		for _, response := range []string{
			"garbage", reply("other-server", 27200),
			reply(testServerID, 0), reply(testServerID, 65536),
			"ICONTEXT-HERE v1 " + testServerID + " +27200",
			reply(testServerID, 27200) + " extra",
			reply(testServerID, 27200) + strings.Repeat(" ", 256),
			reply(testServerID, 27201), reply(testServerID, 27200),
		} {
			conn.WriteToUDPAddrPort([]byte(response), source)
		}
	}()
	address := conn.LocalAddr().(*net.UDPAddr).AddrPort()
	results := Probe(context.Background(), testServerID, int(address.Port()), 100*time.Millisecond, WithTargets(address))
	<-served
	if len(results) != 2 || results[0].Port() != 27200 || results[1].Port() != 27201 {
		t.Fatalf("Probe accepted invalid replies: %v", results)
	}
}

func TestProbeCancellation(t *testing.T) {
	responder := startResponder(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Probe(ctx, testServerID, int(responder.Addr().Port()), time.Hour, WithTargets(responder.Addr()))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Probe ignored cancellation")
	}
}

func TestIPv4BroadcastAddress(t *testing.T) {
	for prefix, want := range map[string]string{
		"192.168.1.7/24": "192.168.1.255",
		"10.4.5.6/16":    "10.4.255.255",
		"172.16.3.5/22":  "172.16.3.255",
		"10.0.0.1/30":    "10.0.0.3",
		"10.0.0.1/0":     "255.255.255.255",
	} {
		if got := broadcast(netip.MustParsePrefix(prefix)); got.String() != want {
			t.Errorf("broadcast(%s) = %s; want %s", prefix, got, want)
		}
	}
}

func startResponder(t *testing.T) *Responder {
	t.Helper()
	responder, err := NewResponder(testServerID, 27200, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { responder.Close() })
	return responder
}

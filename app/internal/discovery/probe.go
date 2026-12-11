package discovery

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sort"
	"time"
)

type ProbeOption func(*probeOptions)

type probeOptions struct {
	targets []netip.AddrPort
	custom  bool
}

// WithTargets replaces broadcast destinations, including their UDP ports.
func WithTargets(targets ...netip.AddrPort) ProbeOption {
	copy := append([]netip.AddrPort(nil), targets...)
	return func(options *probeOptions) {
		options.targets, options.custom = copy, true
	}
}

func Probe(ctx context.Context, serverID string, port int, timeout time.Duration, options ...ProbeOption) []netip.AddrPort {
	if !validServerID(serverID) || port < 1 || port > 65535 || timeout <= 0 || ctx.Err() != nil {
		return nil
	}
	settings := probeOptions{}
	for _, option := range options {
		if option != nil {
			option(&settings)
		}
	}
	if !settings.custom {
		settings.targets = broadcastTargets(uint16(port))
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		return nil
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	sendProbes(conn, serverID, settings.targets)
	return collectReplies(ctx, conn, serverID)
}

func sendProbes(conn *net.UDPConn, serverID string, targets []netip.AddrPort) {
	packet := []byte(request(serverID))
	for _, target := range targets {
		if target.IsValid() && target.Addr().Is4() && target.Port() != 0 {
			conn.WriteToUDPAddrPort(packet, target)
		}
	}
}

func collectReplies(ctx context.Context, conn *net.UDPConn, serverID string) []netip.AddrPort {
	unique := make(map[netip.AddrPort]struct{})
	var packet [64 * 1024]byte
	for ctx.Err() == nil {
		n, source, err := conn.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			break
		}
		port, valid := replyPort(packet[:n], serverID)
		if valid && source.Addr().Is4() && !source.Addr().IsUnspecified() {
			unique[netip.AddrPortFrom(source.Addr(), port)] = struct{}{}
		}
	}
	results := make([]netip.AddrPort, 0, len(unique))
	for address := range unique {
		results = append(results, address)
	}
	sort.Slice(results, func(left, right int) bool { return results[left].Compare(results[right]) < 0 })
	return results
}

func broadcastTargets(port uint16) []netip.AddrPort {
	addresses := map[netip.Addr]struct{}{netip.MustParseAddr("255.255.255.255"): {}}
	interfaces, _ := net.Interfaces()
	for _, device := range interfaces {
		if device.Flags&net.FlagUp != 0 && device.Flags&net.FlagBroadcast != 0 {
			addBroadcasts(addresses, device)
		}
	}
	targets := make([]netip.AddrPort, 0, len(addresses))
	for address := range addresses {
		targets = append(targets, netip.AddrPortFrom(address, port))
	}
	return targets
}

func addBroadcasts(addresses map[netip.Addr]struct{}, device net.Interface) {
	assigned, _ := device.Addrs()
	for _, address := range assigned {
		prefix, err := netip.ParsePrefix(address.String())
		if err == nil && prefix.Addr().Is4() && prefix.Bits() <= 30 {
			addresses[broadcast(prefix)] = struct{}{}
		}
	}
}

func broadcast(prefix netip.Prefix) netip.Addr {
	address := prefix.Addr().As4()
	number := binary.BigEndian.Uint32(address[:]) | (^uint32(0) >> prefix.Bits())
	binary.BigEndian.PutUint32(address[:], number)
	return netip.AddrFrom4(address)
}

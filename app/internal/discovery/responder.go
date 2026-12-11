package discovery

import (
	"errors"
	"net"
	"net/netip"
	"sync"
)

type Responder struct {
	conn      *net.UDPConn
	done      chan struct{}
	closeOnce sync.Once
}

func NewResponder(serverID string, gatewayPort int, listenAddress string) (*Responder, error) {
	if !validServerID(serverID) {
		return nil, errors.New("discovery: server ID must be a nonempty ASCII token of at most 64 bytes")
	}
	if gatewayPort < 1 || gatewayPort > 65535 {
		return nil, errors.New("discovery: gateway port must be between 1 and 65535")
	}
	address, err := net.ResolveUDPAddr("udp4", listenAddress)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", address)
	if err != nil {
		return nil, err
	}
	responder := &Responder{conn: conn, done: make(chan struct{})}
	go responder.serve(request(serverID), []byte(reply(serverID, gatewayPort)))
	return responder, nil
}

func (responder *Responder) Addr() netip.AddrPort {
	return responder.conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

func (responder *Responder) Close() error {
	responder.closeOnce.Do(func() { responder.conn.Close() })
	<-responder.done
	return nil
}

func (responder *Responder) serve(expected string, response []byte) {
	defer close(responder.done)
	// A full datagram buffer avoids platform-specific truncation errors.
	var packet [64 * 1024]byte
	for {
		n, address, err := responder.conn.ReadFromUDPAddrPort(packet[:])
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || n > maxPacketSize || string(packet[:n]) != expected {
			continue
		}
		responder.conn.WriteToUDPAddrPort(response, address)
	}
}

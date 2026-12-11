package tunnel

import (
	"net"
	"sort"
	"time"

	"github.com/hashicorp/yamux"
)

type ClientSnapshot struct {
	Fingerprint string        `json:"fingerprint"`
	Name        string        `json:"name"`
	Connected   bool          `json:"connected"`
	RemoteAddr  string        `json:"remote_addr"`
	Path        string        `json:"path"`
	RTT         time.Duration `json:"rtt"`
	RTTMeasured bool          `json:"rtt_measured"`
	OpenStreams int           `json:"open_streams"`
	BytesIn     uint64        `json:"bytes_in"`
	BytesOut    uint64        `json:"bytes_out"`
	LastSeen    time.Time     `json:"last_seen"`
}

// Snapshot includes previously connected clients and cumulative payload bytes.
func (gateway *Gateway) Snapshot() []ClientSnapshot {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	snapshot := make([]ClientSnapshot, 0, len(gateway.activity))
	for _, client := range gateway.activity {
		snapshot = append(snapshot, client)
	}
	sort.Slice(snapshot, func(left, right int) bool {
		return snapshot[left].Fingerprint < snapshot[right].Fingerprint
	})
	return snapshot
}

func (gateway *Gateway) attach(session *gatewaySession) bool {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	client, found := gateway.clients.Lookup(session.fingerprint)
	if session.ctx.Err() != nil || !found || !client.Enabled {
		return false
	}
	if gateway.sessions[session.fingerprint] == nil {
		gateway.sessions[session.fingerprint] = make(map[*gatewaySession]struct{})
	}
	gateway.sessions[session.fingerprint][session] = struct{}{}
	state := gateway.activity[session.fingerprint]
	state.Fingerprint, state.Name = session.fingerprint, client.Name
	state.Connected = true
	state.RemoteAddr = session.conn.RemoteAddr().String()
	state.Path = remotePath(session.conn.RemoteAddr())
	state.RTT = 0
	state.RTTMeasured = false
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
	gateway.notifyClient(state)
	return true
}

func (gateway *Gateway) detach(session *gatewaySession) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	sessions := gateway.sessions[session.fingerprint]
	delete(sessions, session)
	state := gateway.activity[session.fingerprint]
	state.Connected = len(sessions) > 0
	state.RTT = 0
	state.RTTMeasured = false
	for remaining := range sessions {
		state.RemoteAddr = remaining.conn.RemoteAddr().String()
		state.Path = remotePath(remaining.conn.RemoteAddr())
		state.RTT = remaining.rtt
		state.RTTMeasured = remaining.rttMeasured
		break
	}
	if len(sessions) == 0 {
		delete(gateway.sessions, session.fingerprint)
	}
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
	gateway.notifyClient(state)
}

func (gateway *Gateway) notifyClient(state ClientSnapshot) {
	if gateway.clientListener != nil {
		gateway.clientListener(state)
	}
}

func (gateway *Gateway) beginStream(session *gatewaySession) bool {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	if session.ctx.Err() != nil || !gateway.clients.IsAllowed(session.fingerprint) {
		return false
	}
	state := gateway.activity[session.fingerprint]
	state.OpenStreams++
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
	return true
}

func (gateway *Gateway) endStream(session *gatewaySession) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	state := gateway.activity[session.fingerprint]
	state.OpenStreams--
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
}

func (gateway *Gateway) recordTraffic(session *gatewaySession, incoming bool, bytes int) {
	if bytes == 0 {
		return
	}
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	state := gateway.activity[session.fingerprint]
	if incoming {
		state.BytesIn += uint64(bytes)
	} else {
		state.BytesOut += uint64(bytes)
	}
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
}

func remotePath(address net.Addr) string {
	host, _, err := net.SplitHostPort(address.String())
	if err == nil && net.ParseIP(host).IsLoopback() {
		return "relay"
	}
	return "lan"
}

type meteredStream struct {
	*yamux.Stream
	gateway *Gateway
	session *gatewaySession
}

func (stream *meteredStream) Read(buffer []byte) (int, error) {
	n, err := stream.Stream.Read(buffer)
	stream.gateway.recordTraffic(stream.session, true, n)
	return n, err
}

func (stream *meteredStream) Write(buffer []byte) (int, error) {
	n, err := stream.Stream.Write(buffer)
	stream.gateway.recordTraffic(stream.session, false, n)
	return n, err
}

func (stream *meteredStream) CloseWrite() error {
	return stream.Stream.Close()
}

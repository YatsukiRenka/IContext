package tunnel

import (
	"net"
	"sort"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

type clientActivity struct {
	fingerprint string
	name        string
	remoteAddr  string
	path        string
	connected   bool
	rttMeasured bool
	rtt         time.Duration
	openStreams int
	bytesIn     atomic.Uint64
	bytesOut    atomic.Uint64
	lastSeenNS  atomic.Int64
}

func (activity *clientActivity) touch(at time.Time) {
	next := at.UTC().UnixNano()
	for {
		current := activity.lastSeenNS.Load()
		if next <= current {
			return
		}
		if activity.lastSeenNS.CompareAndSwap(current, next) {
			return
		}
	}
}

func (activity *clientActivity) recordTraffic(incoming bool, n int) {
	if n <= 0 {
		return
	}
	if incoming {
		activity.bytesIn.Add(uint64(n))
	} else {
		activity.bytesOut.Add(uint64(n))
	}
	activity.touch(time.Now())
}

func (activity *clientActivity) snapshot() ClientSnapshot {
	var lastSeen time.Time
	if ns := activity.lastSeenNS.Load(); ns != 0 {
		lastSeen = time.Unix(0, ns).UTC()
	}
	return ClientSnapshot{
		Fingerprint: activity.fingerprint,
		Name:        activity.name,
		Connected:   activity.connected,
		RemoteAddr:  activity.remoteAddr,
		Path:        activity.path,
		RTT:         activity.rtt,
		RTTMeasured: activity.rttMeasured,
		OpenStreams: activity.openStreams,
		BytesIn:     activity.bytesIn.Load(),
		BytesOut:    activity.bytesOut.Load(),
		LastSeen:    lastSeen,
	}
}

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
	snapshot := make([]ClientSnapshot, 0, len(gateway.activity))
	for _, client := range gateway.activity {
		snapshot = append(snapshot, client.snapshot())
	}
	gateway.mu.Unlock()
	sort.Slice(snapshot, func(left, right int) bool {
		return snapshot[left].Fingerprint < snapshot[right].Fingerprint
	})
	return snapshot
}

func (gateway *Gateway) attach(session *gatewaySession) bool {
	gateway.transitionMu.Lock()
	defer gateway.transitionMu.Unlock()
	gateway.mu.Lock()
	// Final synchronized lookup prevents missing a revoke racing session registration.
	client, found := gateway.clients.Lookup(session.fingerprint)
	if session.ctx.Err() != nil || !found || !client.Enabled {
		gateway.mu.Unlock()
		return false
	}
	if gateway.sessions[session.fingerprint] == nil {
		gateway.sessions[session.fingerprint] = make(map[*gatewaySession]struct{})
	}
	gateway.sessions[session.fingerprint][session] = struct{}{}
	state := gateway.activity[session.fingerprint]
	if state == nil {
		state = &clientActivity{fingerprint: session.fingerprint}
		gateway.activity[session.fingerprint] = state
	}
	session.activity = state
	state.name = client.Name
	state.connected = true
	state.remoteAddr = session.conn.RemoteAddr().String()
	state.path = remotePath(session.conn.RemoteAddr())
	state.rtt = 0
	state.rttMeasured = false
	state.touch(time.Now())
	snapshot := state.snapshot()
	listener := gateway.clientListener
	gateway.mu.Unlock()
	if listener != nil {
		listener(snapshot)
	}
	return true
}

func (gateway *Gateway) detach(session *gatewaySession) {
	gateway.transitionMu.Lock()
	defer gateway.transitionMu.Unlock()
	gateway.mu.Lock()
	sessions := gateway.sessions[session.fingerprint]
	delete(sessions, session)
	state := session.activity
	state.connected = len(sessions) > 0
	state.rtt = 0
	state.rttMeasured = false
	for remaining := range sessions {
		state.remoteAddr = remaining.conn.RemoteAddr().String()
		state.path = remotePath(remaining.conn.RemoteAddr())
		state.rtt = remaining.rtt
		state.rttMeasured = remaining.rttMeasured
		break
	}
	if len(sessions) == 0 {
		delete(gateway.sessions, session.fingerprint)
	}
	state.touch(time.Now())
	snapshot := state.snapshot()
	listener := gateway.clientListener
	gateway.mu.Unlock()
	if listener != nil {
		listener(snapshot)
	}
}

func (gateway *Gateway) beginStream(session *gatewaySession) bool {
	if session.ctx.Err() != nil || !gateway.clients.IsAllowed(session.fingerprint) {
		return false
	}
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	if session.ctx.Err() != nil || session.revoked {
		return false
	}
	if _, attached := gateway.sessions[session.fingerprint][session]; !attached {
		return false
	}
	session.activity.openStreams++
	session.activity.touch(time.Now())
	return true
}

func (gateway *Gateway) endStream(session *gatewaySession) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	session.activity.openStreams--
	session.activity.touch(time.Now())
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
	activity *clientActivity
}

func (stream *meteredStream) Read(buffer []byte) (int, error) {
	n, err := stream.Stream.Read(buffer)
	stream.activity.recordTraffic(true, n)
	return n, err
}

func (stream *meteredStream) Write(buffer []byte) (int, error) {
	n, err := stream.Stream.Write(buffer)
	stream.activity.recordTraffic(false, n)
	return n, err
}

func (stream *meteredStream) CloseWrite() error {
	return stream.Stream.Close()
}

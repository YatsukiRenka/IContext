package tunnel

import (
	"time"

	"github.com/hashicorp/yamux"
)

func (gateway *Gateway) measureRTT(session *gatewaySession, mux *yamux.Session) {
	ticker := time.NewTicker(gateway.pingInterval)
	defer ticker.Stop()
	for {
		rtt, err := mux.Ping()
		if err == nil {
			gateway.recordRTT(session, rtt)
		}
		select {
		case <-session.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (gateway *Gateway) recordRTT(session *gatewaySession, rtt time.Duration) {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	if session.ctx.Err() != nil {
		return
	}
	if _, attached := gateway.sessions[session.fingerprint][session]; !attached {
		return
	}
	session.rtt = rtt
	session.rttMeasured = true
	state := gateway.activity[session.fingerprint]
	// A draining session must not overwrite the current path's latency.
	if state.RemoteAddr == session.conn.RemoteAddr().String() {
		state.RTT = rtt
		state.RTTMeasured = true
	}
	state.LastSeen = time.Now().UTC()
	gateway.activity[session.fingerprint] = state
}

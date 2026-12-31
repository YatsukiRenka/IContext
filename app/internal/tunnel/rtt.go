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
	if session.ctx.Err() != nil || session.revoked {
		return
	}
	if _, attached := gateway.sessions[session.fingerprint][session]; !attached {
		return
	}
	session.rtt = rtt
	session.rttMeasured = true
	state := session.activity
	// A draining session must not overwrite the current path's latency.
	if state.remoteAddr == session.conn.RemoteAddr().String() {
		state.rtt = rtt
		state.rttMeasured = true
	}
	state.touch(time.Now())
}

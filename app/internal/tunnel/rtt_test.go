package tunnel

import (
	"testing"
	"time"
)

func TestGatewayRTTRefreshesWithoutPayload(t *testing.T) {
	fixture := newFixture(t, nil, func(gateway *Gateway) {
		if gateway.pingInterval != 15*time.Second {
			t.Fatalf("ping interval = %v; want 15s", gateway.pingInterval)
		}
		gateway.pingInterval = 20 * time.Millisecond
	})
	session := fixture.dial(t)
	eventually(t, time.Second, func() bool { return fixture.snapshot(t).RTTMeasured })
	first := fixture.snapshot(t)
	eventually(t, time.Second, func() bool { return fixture.snapshot(t).LastSeen.After(first.LastSeen) })
	state := fixture.snapshot(t)
	if !state.Connected || !state.RTTMeasured || state.RTT < 0 || state.OpenStreams != 0 || state.BytesIn != 0 || state.BytesOut != 0 {
		t.Fatalf("RTT refresh changed payload accounting: %+v", state)
	}
	session.Close()
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return !state.Connected && !state.RTTMeasured && state.RTT == 0
	})
}

func TestGatewayRTTTracksEachLiveSession(t *testing.T) {
	fixture := newFixture(t, nil, func(gateway *Gateway) { gateway.pingInterval = 20 * time.Millisecond })
	first, second := fixture.dial(t), fixture.dial(t)
	eventually(t, time.Second, func() bool {
		return measuredSessions(fixture.gateway, fixture.fingerprint) == 2
	})
	if state := fixture.snapshot(t); !state.RTTMeasured || state.RTT < 0 || state.RemoteAddr != second.conn.LocalAddr().String() {
		t.Fatalf("new session has no current RTT: %+v", state)
	}
	second.Close()
	eventually(t, time.Second, func() bool {
		state := fixture.snapshot(t)
		return state.Connected && state.RTTMeasured && state.RTT >= 0 && state.RemoteAddr == first.conn.LocalAddr().String()
	})
	first.Close()
	eventually(t, time.Second, func() bool { return !fixture.snapshot(t).Connected })
}

func measuredSessions(gateway *Gateway, fingerprint string) int {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	count := 0
	for session := range gateway.sessions[fingerprint] {
		if session.rttMeasured {
			count++
		}
	}
	return count
}

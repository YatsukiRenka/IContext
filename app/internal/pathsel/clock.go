package pathsel

import (
	"context"
	"time"

	"icontext/internal/tunnel"
)

type Timer interface {
	Stop() bool
}

type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock includes transport idle age so tests need not change tunnel timestamps.
type Clock interface {
	Now() time.Time
	AfterFunc(time.Duration, func()) Timer
	NewTicker(time.Duration) Ticker
	Idle(*tunnel.Stream) time.Duration
}

type realClock struct{}

func (realClock) Now() time.Time {
	return time.Now()
}

func (realClock) AfterFunc(delay time.Duration, callback func()) Timer {
	return time.AfterFunc(delay, callback)
}

func (realClock) NewTicker(interval time.Duration) Ticker {
	return realTicker{time.NewTicker(interval)}
}

func (realClock) Idle(stream *tunnel.Stream) time.Duration {
	return stream.Idle()
}

type realTicker struct {
	*time.Ticker
}

func (ticker realTicker) C() <-chan time.Time {
	return ticker.Ticker.C
}

func withTimeout(parent context.Context, clock Clock, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	timer := clock.AfterFunc(timeout, cancel)
	return ctx, func() {
		timer.Stop()
		cancel()
	}
}

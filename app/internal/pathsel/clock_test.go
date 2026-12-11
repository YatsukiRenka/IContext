package pathsel

import (
	"sync"
	"time"

	"icontext/internal/tunnel"
)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  map[*fakeTimer]struct{}
	tickers map[*fakeTicker]struct{}
	traffic map[*tunnel.Stream]time.Time
}

type fakeTimer struct {
	clock    *fakeClock
	when     time.Time
	callback func()
}

type fakeTicker struct {
	clock    *fakeClock
	interval time.Duration
	next     time.Time
	ticks    chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{
		now: time.Now(), timers: make(map[*fakeTimer]struct{}),
		tickers: make(map[*fakeTicker]struct{}), traffic: make(map[*tunnel.Stream]time.Time),
	}
}

func (clock *fakeClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *fakeClock) AfterFunc(delay time.Duration, callback func()) Timer {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	timer := &fakeTimer{clock, clock.now.Add(delay), callback}
	clock.timers[timer] = struct{}{}
	return timer
}

func (clock *fakeClock) NewTicker(interval time.Duration) Ticker {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	ticker := &fakeTicker{clock, interval, clock.now.Add(interval), make(chan time.Time, 1)}
	clock.tickers[ticker] = struct{}{}
	return ticker
}

func (clock *fakeClock) Idle(stream *tunnel.Stream) time.Duration {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	if last, found := clock.traffic[stream]; found {
		return clock.now.Sub(last)
	}
	return stream.Idle()
}

// recordTraffic maps successful real stream I/O onto virtual time.
func (clock *fakeClock) recordTraffic(stream *tunnel.Stream) {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.traffic[stream] = clock.now
}

func (clock *fakeClock) advance(elapsed time.Duration) {
	clock.mu.Lock()
	clock.now = clock.now.Add(elapsed)
	var callbacks []func()
	for timer := range clock.timers {
		if !timer.when.After(clock.now) {
			delete(clock.timers, timer)
			callbacks = append(callbacks, timer.callback)
		}
	}
	for ticker := range clock.tickers {
		if !ticker.next.After(clock.now) {
			ticker.next = clock.now.Add(ticker.interval)
			select {
			case ticker.ticks <- clock.now:
			default:
			}
		}
	}
	clock.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
}

func (clock *fakeClock) hasTicker(interval time.Duration) bool {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	for ticker := range clock.tickers {
		if ticker.interval == interval {
			return true
		}
	}
	return false
}

func (timer *fakeTimer) Stop() bool {
	timer.clock.mu.Lock()
	defer timer.clock.mu.Unlock()
	_, found := timer.clock.timers[timer]
	delete(timer.clock.timers, timer)
	return found
}

func (ticker *fakeTicker) C() <-chan time.Time {
	return ticker.ticks
}

func (ticker *fakeTicker) Stop() {
	ticker.clock.mu.Lock()
	defer ticker.clock.mu.Unlock()
	delete(ticker.clock.tickers, ticker)
}

package pathsel

import (
	"context"
	"fmt"
	"net"
	"time"

	"icontext/internal/tunnel"
)

type managerLoop struct {
	manager    *Manager
	current    *tunnel.Session
	path       string
	address    string
	retired    map[*tunnel.Session]struct{}
	evaluation <-chan selection
	cancelEval context.CancelFunc
	drainTimer Ticker
	rtts       chan rttResult
	pinging    map[*tunnel.Session]bool
	pending    bool
}

type rttResult struct {
	session *tunnel.Session
	rtt     time.Duration
	err     error
}

func (manager *Manager) run() {
	defer close(manager.done)
	loop := &managerLoop{
		manager: manager, path: PathOffline, retired: make(map[*tunnel.Session]struct{}),
		rtts: make(chan rttResult), pinging: make(map[*tunnel.Session]bool),
	}
	defer loop.shutdown()
	periodic := manager.clock.NewTicker(reevaluateInterval)
	defer periodic.Stop()
	changes := manager.options.NetworkChanges
	loop.reevaluate()
	for {
		select {
		case <-manager.ctx.Done():
			return
		case <-periodic.C():
			loop.reevaluate()
		case <-manager.updates:
			loop.stopEvaluation()
			loop.reevaluate()
		case _, open := <-changes:
			if !open {
				changes = nil
			}
			loop.reevaluate()
		case <-loop.sessionDone():
			loop.sessionDied()
		case result := <-loop.evaluation:
			loop.selected(result)
		case result := <-loop.rtts:
			loop.measured(result)
		case <-loop.drainTicks():
			loop.drain()
		}
	}
}

func (loop *managerLoop) reevaluate() {
	if loop.evaluation != nil {
		loop.pending = true
		return
	}
	if loop.path == PathLAN && alive(loop.current) {
		loop.measureRTT()
		return
	}
	ctx, cancel := context.WithCancel(loop.manager.ctx)
	results := make(chan selection)
	loop.evaluation, loop.cancelEval = results, cancel
	current := loop.current
	loop.manager.workers.Add(1)
	go func() {
		defer loop.manager.workers.Done()
		result := loop.manager.selectPath(ctx, current)
		select {
		case results <- result:
		case <-ctx.Done():
			if result.session != current {
				closeSession(result.session)
			}
		}
	}()
}

func (loop *managerLoop) selected(result selection) {
	loop.stopEvaluation()
	defer loop.resumePending()
	if !alive(result.session) {
		closeSession(result.session)
		loop.manager.setError(result.err)
		return
	}
	if result.session == loop.current {
		loop.manager.setError(result.err)
		loop.measureRTT()
		return
	}
	previous, previousPath := loop.current, loop.path
	loop.current, loop.path, loop.address = result.session, result.path, result.address
	loop.manager.publish(result.session, result.path, result.address, result.err)
	loop.measureRTT()
	if previous != nil && previousPath == PathRelay && result.path == PathLAN {
		loop.retire(previous)
		return
	}
	closeSession(previous)
}

func (loop *managerLoop) resumePending() {
	if loop.pending {
		loop.pending = false
		loop.reevaluate()
	}
}

func (loop *managerLoop) sessionDone() <-chan struct{} {
	if loop.current == nil {
		return nil
	}
	return loop.current.Done()
}

func (loop *managerLoop) sessionDied() {
	loop.stopEvaluation()
	err := fmt.Errorf("pathsel: %s %s: session closed", loop.path, loop.address)
	loop.manager.publish(nil, PathOffline, "", err)
	closeSession(loop.current)
	loop.current, loop.path, loop.address = nil, PathOffline, ""
	loop.reevaluate()
}

func (loop *managerLoop) stopEvaluation() {
	if loop.cancelEval != nil {
		loop.cancelEval()
	}
	loop.evaluation, loop.cancelEval = nil, nil
}

func (loop *managerLoop) measureRTT() {
	if loop.current == nil || loop.pinging[loop.current] {
		return
	}
	session := loop.current
	loop.pinging[session] = true
	loop.manager.workers.Add(1)
	go func() {
		defer loop.manager.workers.Done()
		rtt, err := session.RTT()
		select {
		case loop.rtts <- rttResult{session, rtt, err}:
		case <-loop.manager.ctx.Done():
		}
	}()
}

func (loop *managerLoop) measured(result rttResult) {
	delete(loop.pinging, result.session)
	if loop.current != result.session {
		return
	}
	if result.err != nil {
		loop.manager.setError(fmt.Errorf("pathsel: %s %s RTT: %w", loop.path, loop.address, result.err))
		closeSession(loop.current)
		return
	}
	loop.manager.mu.Lock()
	loop.manager.status.RTT = result.rtt
	loop.manager.mu.Unlock()
}

func (loop *managerLoop) retire(session *tunnel.Session) {
	loop.retired[session] = struct{}{}
	if loop.drainTimer == nil {
		loop.drainTimer = loop.manager.clock.NewTicker(drainInterval)
	}
	loop.drain()
}

func (loop *managerLoop) drainTicks() <-chan time.Time {
	if loop.drainTimer == nil {
		return nil
	}
	return loop.drainTimer.C()
}

func (loop *managerLoop) drain() {
	for session := range loop.retired {
		for _, stream := range session.ActiveStreams() {
			if loop.manager.clock.Idle(stream) >= drainIdle {
				stream.Close()
			}
		}
		if session.Streams() == 0 || !alive(session) {
			closeSession(session)
			delete(loop.retired, session)
		}
	}
	if len(loop.retired) == 0 && loop.drainTimer != nil {
		loop.drainTimer.Stop()
		loop.drainTimer = nil
	}
}

func (loop *managerLoop) shutdown() {
	loop.manager.cancel()
	loop.stopEvaluation()
	loop.manager.publish(nil, PathOffline, "", net.ErrClosed)
	closeSession(loop.current)
	for session := range loop.retired {
		closeSession(session)
	}
	if loop.drainTimer != nil {
		loop.drainTimer.Stop()
	}
	loop.manager.workers.Wait()
}

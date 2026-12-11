package tunnel

import (
	"context"
	"errors"
	"net"
	"sync"
)

type listenerGroup struct {
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	listener  net.Listener
	conns     map[net.Conn]struct{}
	started   bool
	closed    bool
	wait      sync.WaitGroup
	closeOnce sync.Once
}

func newListenerGroup() *listenerGroup {
	ctx, cancel := context.WithCancel(context.Background())
	return &listenerGroup{ctx: ctx, cancel: cancel, conns: make(map[net.Conn]struct{})}
}

func (group *listenerGroup) serve(listener net.Listener, handle func(context.Context, net.Conn)) error {
	if err := group.start(listener); err != nil {
		return err
	}
	defer group.wait.Done()
	defer listener.Close()
	for {
		conn, err := listener.Accept()
		if err != nil {
			return group.acceptError(err)
		}
		if !group.add(conn) {
			conn.Close()
			return nil
		}
		go group.handle(conn, handle)
	}
}

func (group *listenerGroup) start(listener net.Listener) error {
	group.mu.Lock()
	defer group.mu.Unlock()
	if group.closed {
		return net.ErrClosed
	}
	if listener == nil {
		return errors.New("tunnel: listener is required")
	}
	if group.started {
		return errors.New("tunnel: already serving")
	}
	group.started = true
	group.listener = listener
	group.wait.Add(1)
	return nil
}

func (group *listenerGroup) add(conn net.Conn) bool {
	group.mu.Lock()
	defer group.mu.Unlock()
	if group.closed {
		return false
	}
	group.conns[conn] = struct{}{}
	group.wait.Add(1)
	return true
}

func (group *listenerGroup) handle(conn net.Conn, handle func(context.Context, net.Conn)) {
	defer group.wait.Done()
	defer group.remove(conn)
	defer conn.Close()
	handle(group.ctx, conn)
}

func (group *listenerGroup) remove(conn net.Conn) {
	group.mu.Lock()
	defer group.mu.Unlock()
	delete(group.conns, conn)
}

func (group *listenerGroup) acceptError(err error) error {
	if group.ctx.Err() != nil {
		return nil
	}
	return err
}

func (group *listenerGroup) close() error {
	group.closeOnce.Do(func() {
		group.mu.Lock()
		group.closed = true
		group.cancel()
		listener := group.listener
		conns := make([]net.Conn, 0, len(group.conns))
		for conn := range group.conns {
			conns = append(conns, conn)
		}
		group.mu.Unlock()
		if listener != nil {
			listener.Close()
		}
		for _, conn := range conns {
			conn.Close()
		}
		group.wait.Wait()
	})
	return nil
}

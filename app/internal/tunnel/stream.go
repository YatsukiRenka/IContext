package tunnel

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

type Stream struct {
	conn        *yamux.Stream
	session     *Session
	closed      atomic.Bool
	closeOnce   sync.Once
	writeMu     sync.Mutex
	mu          sync.Mutex
	lastTraffic time.Time
}

func (stream *Stream) Read(buffer []byte) (int, error) {
	if stream.closed.Load() {
		return 0, net.ErrClosed
	}
	n, err := stream.conn.Read(buffer)
	if n > 0 {
		stream.touch()
	}
	return n, err
}

func (stream *Stream) Write(buffer []byte) (int, error) {
	stream.writeMu.Lock()
	defer stream.writeMu.Unlock()
	if stream.closed.Load() {
		return 0, net.ErrClosed
	}
	total := 0
	// Record progress during large writes blocked by stream flow control.
	for len(buffer) > 0 {
		n, err := stream.conn.Write(buffer[:min(len(buffer), 32*1024)])
		total += n
		buffer = buffer[n:]
		if n > 0 {
			stream.touch()
		}
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

// CloseWrite sends FIN while preserving the response direction.
func (stream *Stream) CloseWrite() error {
	if stream.closed.Load() {
		return net.ErrClosed
	}
	return stream.conn.Close()
}

func (stream *Stream) Close() error {
	stream.closeOnce.Do(func() {
		stream.mu.Lock()
		stream.closed.Store(true)
		stream.conn.SetDeadline(time.Now())
		stream.mu.Unlock()
		stream.session.removeStream(stream)
		stream.conn.Close()
	})
	return nil
}

func (stream *Stream) Idle() time.Duration {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	return time.Since(stream.lastTraffic)
}

func (stream *Stream) touch() {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	stream.lastTraffic = time.Now()
}

func (stream *Stream) LocalAddr() net.Addr {
	return stream.conn.LocalAddr()
}

func (stream *Stream) RemoteAddr() net.Addr {
	return stream.conn.RemoteAddr()
}

func (stream *Stream) SetDeadline(deadline time.Time) error {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if stream.closed.Load() {
		return net.ErrClosed
	}
	return stream.conn.SetDeadline(deadline)
}

func (stream *Stream) SetReadDeadline(deadline time.Time) error {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if stream.closed.Load() {
		return net.ErrClosed
	}
	return stream.conn.SetReadDeadline(deadline)
}

func (stream *Stream) SetWriteDeadline(deadline time.Time) error {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if stream.closed.Load() {
		return net.ErrClosed
	}
	return stream.conn.SetWriteDeadline(deadline)
}

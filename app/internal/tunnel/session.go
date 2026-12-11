package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"icontext/internal/pki"
)

type Session struct {
	conn      net.Conn
	mux       *yamux.Session
	done      chan struct{}
	mu        sync.Mutex
	closed    bool
	streams   map[*Stream]struct{}
	closeOnce sync.Once
}

func Dial(ctx context.Context, address string, tlsConfig *tls.Config) (*Session, error) {
	if tlsConfig == nil || tlsConfig.RootCAs == nil || tlsConfig.InsecureSkipVerify {
		return nil, errors.New("tunnel: verified TLS configuration with explicit CA roots is required")
	}
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("tunnel: dial: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	session, err := connect(ctx, raw, tlsConfig)
	if err != nil {
		raw.Close()
		return nil, err
	}
	if !stop() {
		session.Close()
		return nil, ctx.Err()
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		session.Close()
		return nil, err
	}
	return session, nil
}

func connect(ctx context.Context, raw net.Conn, tlsConfig *tls.Config) (*Session, error) {
	config := tlsConfig.Clone()
	config.MinVersion, config.MaxVersion = tls.VersionTLS13, tls.VersionTLS13
	config.ServerName = pki.GatewayName
	deadline, _ := ctx.Deadline()
	raw.SetDeadline(deadline)
	conn := tls.Client(raw, config)
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, fmt.Errorf("tunnel: handshake: %w", err)
	}
	mux, err := yamux.Client(conn, muxConfig())
	if err != nil {
		return nil, err
	}
	session := &Session{conn: raw, mux: mux, done: make(chan struct{}), streams: make(map[*Stream]struct{})}
	go session.watch()
	// TLS 1.3 may report client handshake success before server authorization fails.
	if _, err := mux.Ping(); err != nil {
		session.Close()
		return nil, fmt.Errorf("tunnel: confirm gateway session: %w", err)
	}
	return session, nil
}

func (session *Session) Open(target string) (net.Conn, error) {
	return session.OpenContext(context.Background(), target)
}

func (session *Session) OpenContext(ctx context.Context, target string) (net.Conn, error) {
	return session.open(ctx, target)
}

func (session *Session) open(ctx context.Context, target string) (*Stream, error) {
	if !validTarget(target) {
		return nil, errors.New("tunnel: target must contain 1 to 255 ASCII bytes")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := session.mux.OpenStream()
	if err != nil {
		return nil, err
	}
	stream := &Stream{conn: raw, session: session, lastTraffic: time.Now()}
	if !session.addStream(stream) {
		closeConn(raw)
		return nil, net.ErrClosed
	}
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	defer stop()
	if err := requestTarget(raw, target); err != nil {
		stream.Close()
		return nil, err
	}
	if !stop() {
		stream.Close()
		return nil, ctx.Err()
	}
	stream.touch()
	return stream, nil
}

func requestTarget(stream *yamux.Stream, target string) error {
	stream.SetDeadline(time.Now().Add(headerTimeout))
	defer stream.SetDeadline(time.Time{})
	header := append([]byte{byte(len(target))}, target...)
	if _, err := stream.Write(header); err != nil {
		return err
	}
	var status [1]byte
	if _, err := io.ReadFull(stream, status[:]); err != nil {
		return err
	}
	if status[0] != StatusOK {
		return &OpenError{Target: target, Status: status[0]}
	}
	return nil
}

// RTT is at least 1us: the coarse Windows clock can read a loopback ping as 0,
// and callers treat 0 as "not measured".
func (session *Session) RTT() (time.Duration, error) {
	rtt, err := session.mux.Ping()
	if err == nil && rtt <= 0 {
		rtt = time.Microsecond
	}
	return rtt, err
}

func (session *Session) Done() <-chan struct{} {
	return session.done
}

func (session *Session) Streams() int {
	session.mu.Lock()
	defer session.mu.Unlock()
	return len(session.streams)
}

// ActiveStreams returns a copy for callers draining an old session by idle time.
func (session *Session) ActiveStreams() []*Stream {
	session.mu.Lock()
	defer session.mu.Unlock()
	streams := make([]*Stream, 0, len(session.streams))
	for stream := range session.streams {
		streams = append(streams, stream)
	}
	return streams
}

func (session *Session) Close() error {
	session.shutdown()
	<-session.done
	return nil
}

func (session *Session) watch() {
	defer close(session.done)
	// The protocol permits only client-initiated streams.
	session.mux.AcceptStream()
	session.shutdown()
}

func (session *Session) shutdown() {
	session.closeOnce.Do(func() {
		session.conn.Close()
		session.mux.Close()
		session.mu.Lock()
		session.closed = true
		session.mu.Unlock()
		for _, stream := range session.ActiveStreams() {
			stream.Close()
		}
	})
}

func (session *Session) addStream(stream *Stream) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return false
	}
	session.streams[stream] = struct{}{}
	return true
}

func (session *Session) removeStream(stream *Stream) {
	session.mu.Lock()
	defer session.mu.Unlock()
	delete(session.streams, stream)
}

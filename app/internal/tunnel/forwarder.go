package tunnel

import (
	"context"
	"errors"
	"net"
)

type SessionSource interface {
	Current() (*Session, error)
}

type Forwarder struct {
	group  *listenerGroup
	target string
	source SessionSource
}

func NewForwarder(target string, source SessionSource) (*Forwarder, error) {
	if source == nil {
		return nil, errors.New("tunnel: session source is required")
	}
	if !validTarget(target) {
		return nil, errors.New("tunnel: target must contain 1 to 255 ASCII bytes")
	}
	return &Forwarder{group: newListenerGroup(), target: target, source: source}, nil
}

func (forwarder *Forwarder) Serve(listener net.Listener) error {
	return forwarder.group.serve(listener, forwarder.handle)
}

func (forwarder *Forwarder) Close() error {
	return forwarder.group.close()
}

func (forwarder *Forwarder) handle(ctx context.Context, local net.Conn) {
	session, err := forwarder.source.Current()
	if err != nil || session == nil {
		return
	}
	stream, err := session.open(ctx, forwarder.target)
	if err != nil {
		return
	}
	defer stream.Close()
	copyBoth(ctx, local, stream)
}

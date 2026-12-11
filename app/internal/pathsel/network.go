package pathsel

import "sync"

type NetworkChangeSource interface {
	Changes() <-chan struct{}
	Close() error
}

type networkSource struct {
	changes chan struct{}
	cancel  func() error
	mu      sync.Mutex
	closed  bool
}

func (source *networkSource) Changes() <-chan struct{} {
	return source.changes
}

func (source *networkSource) Close() error {
	source.mu.Lock()
	defer source.mu.Unlock()
	if source.closed {
		return nil
	}
	if err := source.cancel(); err != nil {
		return err
	}
	source.closed = true
	close(source.changes)
	return nil
}

func (source *networkSource) notify() {
	select {
	case source.changes <- struct{}{}:
	default:
	}
}

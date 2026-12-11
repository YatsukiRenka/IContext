package clientapp

import (
	"context"
	"errors"

	"icontext/internal/tunnel"
)

func (run *runtime) observeDial(address string, relay bool, dial func() (*tunnel.Session, error)) (*tunnel.Session, error) {
	run.mu.Lock()
	run.dialing++
	run.mu.Unlock()
	session, err := dial()
	run.mu.Lock()
	defer run.mu.Unlock()
	run.dialing--
	path := &run.lanPath
	if relay {
		path = &run.relayPath
	}
	if err == nil {
		path.Address, path.LastError = address, ""
	} else if !errors.Is(err, context.Canceled) {
		path.LastError = err.Error()
	}
	return session, err
}

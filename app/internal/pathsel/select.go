package pathsel

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"icontext/internal/tunnel"
)

type selection struct {
	session *tunnel.Session
	path    string
	address string
	err     error
}

type lanRace struct {
	manager   *Manager
	options   Options
	ctx       context.Context
	results   chan selection
	attempted map[string]bool
	pending   map[string]bool
	failures  []error
}

func (manager *Manager) selectPath(ctx context.Context, current *tunnel.Session) selection {
	options := manager.candidateOptions()
	lan := manager.selectLANOptions(ctx, options)
	if lan.session != nil || ctx.Err() != nil {
		return lan
	}
	if alive(current) {
		return selection{current, PathRelay, options.RelayAddress, lan.err}
	}
	ctx, cancel := withTimeout(ctx, manager.clock, relayBudget)
	defer cancel()
	address := options.RelayAddress
	session, err := options.Dial(ctx, address, options.TLSConfig)
	err = dialError(ctx, session, err)
	if err != nil {
		closeSession(session)
		err = errors.Join(lan.err, fmt.Errorf("pathsel: relay %s: %w", address, err))
		return selection{err: err}
	}
	return selection{session, PathRelay, address, lan.err}
}

func (manager *Manager) selectLAN(ctx context.Context) selection {
	return manager.selectLANOptions(ctx, manager.candidateOptions())
}

func (manager *Manager) selectLANOptions(ctx context.Context, options Options) selection {
	ctx, cancel := withTimeout(ctx, manager.clock, lanBudget)
	defer cancel()
	race := &lanRace{
		manager: manager, ctx: ctx, results: make(chan selection),
		options:   options,
		attempted: make(map[string]bool), pending: make(map[string]bool),
	}
	for _, address := range options.ManualLANAddresses {
		race.start(address)
	}
	discovered := manager.discoverOptions(ctx, options)
	for len(race.pending) != 0 || discovered != nil {
		select {
		case result := <-race.results:
			if race.accept(result) {
				return selection{result.session, PathLAN, result.address, errors.Join(race.failures...)}
			}
		case addresses := <-discovered:
			race.startDiscovered(addresses)
			discovered = nil
		case <-ctx.Done():
			return selection{err: race.timeout(discovered != nil)}
		}
	}
	if len(race.failures) == 0 {
		return selection{err: errors.New("pathsel: no LAN candidates")}
	}
	return selection{err: errors.Join(race.failures...)}
}

func (manager *Manager) discover(ctx context.Context) <-chan []netip.AddrPort {
	return manager.discoverOptions(ctx, manager.candidateOptions())
}

func (manager *Manager) discoverOptions(ctx context.Context, options Options) <-chan []netip.AddrPort {
	if options.Discover == nil {
		return nil
	}
	results := make(chan []netip.AddrPort)
	manager.workers.Add(1)
	go func() {
		defer manager.workers.Done()
		// Leave time for TLS after a probe finishes collecting replies.
		probeCtx, cancel := withTimeout(ctx, manager.clock, discoveryBudget)
		defer cancel()
		addresses := options.Discover(probeCtx)
		select {
		case results <- addresses:
		case <-ctx.Done():
		}
	}()
	return results
}

func (race *lanRace) start(address string) {
	address = strings.TrimSpace(address)
	if address == "" || race.attempted[address] {
		return
	}
	race.attempted[address], race.pending[address] = true, true
	race.manager.workers.Add(1)
	go func() {
		defer race.manager.workers.Done()
		session, err := race.options.Dial(race.ctx, address, race.options.TLSConfig)
		err = dialError(race.ctx, session, err)
		if err != nil {
			closeSession(session)
			session = nil
		}
		result := selection{session: session, address: address, err: err}
		select {
		case race.results <- result:
		case <-race.ctx.Done():
			closeSession(session)
		}
	}()
}

func (race *lanRace) startDiscovered(addresses []netip.AddrPort) {
	for _, address := range addresses {
		if address.IsValid() && address.Port() != 0 {
			race.start(address.String())
		}
	}
}

func (race *lanRace) accept(result selection) bool {
	delete(race.pending, result.address)
	if result.err == nil {
		result.err = dialError(race.ctx, result.session, nil)
	}
	if result.err != nil {
		closeSession(result.session)
		race.failures = append(race.failures, fmt.Errorf("pathsel: LAN %s: %w", result.address, result.err))
		return false
	}
	return true
}

func (race *lanRace) timeout(discovering bool) error {
	for address := range race.pending {
		race.failures = append(race.failures, fmt.Errorf("pathsel: LAN %s: %w", address, race.ctx.Err()))
	}
	if discovering {
		race.failures = append(race.failures, fmt.Errorf("pathsel: LAN discovery: %w", race.ctx.Err()))
	}
	return errors.Join(race.failures...)
}

func dialError(ctx context.Context, session *tunnel.Session, err error) error {
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !alive(session) {
		return errors.New("gateway session closed before selection")
	}
	return nil
}

func closeSession(session *tunnel.Session) {
	if session != nil {
		session.Close()
	}
}

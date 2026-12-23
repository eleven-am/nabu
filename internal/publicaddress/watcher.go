package publicaddress

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync/atomic"
	"time"
)

type Lookup func(ctx context.Context) (netip.Addr, error)

type Watcher struct {
	lookups []Lookup
	every   time.Duration
	log     *slog.Logger
	current atomic.Pointer[netip.Addr]
}

// Fixed returns a watcher that always reports the configured address and never looks it up.
func Fixed(address netip.Addr) *Watcher {
	watcher := &Watcher{}
	watcher.current.Store(&address)
	return watcher
}

func Detected(log *slog.Logger, every time.Duration, lookups ...Lookup) *Watcher {
	return &Watcher{lookups: lookups, every: every, log: log}
}

func (w *Watcher) Address() netip.Addr {
	if address := w.current.Load(); address != nil {
		return *address
	}
	return netip.Addr{}
}

// Run refreshes the address immediately and then on every interval until ctx ends. A watcher without lookups returns at once.
func (w *Watcher) Run(ctx context.Context) error {
	if !w.hasLookups() {
		return nil
	}
	ticker := time.NewTicker(w.every)
	defer ticker.Stop()
	for {
		w.Refresh(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// Refresh learns the address once. On a watcher without lookups it does nothing.
func (w *Watcher) Refresh(ctx context.Context) {
	if !w.hasLookups() {
		return
	}
	address, err := w.lookup(ctx)
	if err != nil {
		if ctx.Err() == nil {
			w.log.WarnContext(ctx, "could not learn the network's public address; syncs from a private network count as background until it is known", "error", err.Error())
		}
		return
	}
	if previous := w.current.Swap(&address); previous == nil || *previous != address {
		w.log.InfoContext(ctx, "learned the network's public address")
	}
}

func (w *Watcher) hasLookups() bool {
	return len(w.lookups) > 0
}

func (w *Watcher) lookup(ctx context.Context) (netip.Addr, error) {
	var failures []error
	for _, lookup := range w.lookups {
		address, err := lookup(ctx)
		if err == nil {
			return address, nil
		}
		failures = append(failures, err)
	}
	return netip.Addr{}, errors.Join(failures...)
}

package publicaddress

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync/atomic"
	"time"
)

// Lookup learns the network's current public address from one source. It returns an
// error when the source cannot answer with a public address.
type Lookup func(ctx context.Context) (netip.Addr, error)

// Watcher holds the network's last learned public address and, when built by Detected,
// keeps it fresh. Address is safe to call while Run or Refresh executes.
type Watcher struct {
	lookups []Lookup
	every   time.Duration
	log     *slog.Logger
	current atomic.Pointer[netip.Addr]
}

// Fixed returns a Watcher that always reports address and never looks anything up.
// Run returns immediately. The zero address means no address is known.
func Fixed(address netip.Addr) *Watcher {
	watcher := &Watcher{}
	watcher.current.Store(&address)
	return watcher
}

// Detected returns a Watcher that learns the address from lookups, tried in order, and
// relearns it every interval once Run is started. Until the first successful lookup,
// Address reports the zero address. log receives lookup failures and address changes.
func Detected(log *slog.Logger, every time.Duration, lookups ...Lookup) *Watcher {
	return &Watcher{lookups: lookups, every: every, log: log}
}

// Address returns the last learned public address, or the zero address when none is
// known.
func (w *Watcher) Address() netip.Addr {
	if address := w.current.Load(); address != nil {
		return *address
	}
	return netip.Addr{}
}

// Run refreshes the address immediately and then every interval until ctx is
// cancelled, and returns nil. It returns nil at once when the Watcher has no lookups.
func (w *Watcher) Run(ctx context.Context) error {
	if len(w.lookups) == 0 {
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

// Refresh asks the lookups for the address and stores the first answer. When every
// lookup fails it logs a warning, unless ctx is cancelled, and keeps the previous
// address.
func (w *Watcher) Refresh(ctx context.Context) {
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

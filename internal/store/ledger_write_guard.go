package store

import (
	"context"
	"errors"
	"sync"

	"github.com/eleven-am/golem/go/golem"
)

var errLedgerCategoryChanged = errors.New("category assignment overtook ledger regroup")

// ledgerState serialises full regroups separately from their write batches. A
// category assignment can write during planning and supersede the resulting plan.
type ledgerState struct {
	regroup        sync.Mutex
	write          sync.Mutex
	categoryWrites uint64
}

func (state *ledgerState) commitCategory(change func() error) error {
	state.write.Lock()
	defer state.write.Unlock()
	if err := change(); err != nil {
		return err
	}
	state.categoryWrites++
	return nil
}

func (state *ledgerState) regroupWriter(system System[Principal]) regroupWriter {
	state.write.Lock()
	defer state.write.Unlock()
	return regroupWriter{system: system, state: state, plannedAt: state.categoryWrites}
}

type regroupWriter struct {
	system    System[Principal]
	state     *ledgerState
	plannedAt uint64
}

func (writer regroupWriter) transaction(ctx context.Context, work func(*SystemTx[Principal]) error) error {
	writer.state.write.Lock()
	defer writer.state.write.Unlock()
	if writer.plannedAt != writer.state.categoryWrites {
		return errLedgerCategoryChanged
	}
	return writer.system.Transaction(ctx, work, golem.RetryConflicts(syncConflictRetries))
}

package store

import (
	"context"
	"errors"
	"sync"

	"github.com/eleven-am/golem/go/golem"
)

var errLedgerCorrectionChanged = errors.New("ledger corrections changed during regroup")

// ledgerState serialises full regroups separately from their write batches. A
// correction can commit during planning and supersede the resulting plan.
type ledgerState struct {
	regroup            sync.Mutex
	write              sync.Mutex
	correctionRevision uint64
}

func (state *ledgerState) commitCorrection(change func() error) error {
	state.write.Lock()
	defer state.write.Unlock()
	if err := change(); err != nil {
		return err
	}
	state.correctionRevision++
	return nil
}

func (state *ledgerState) regroupWriter(system System[Principal]) regroupWriter {
	state.write.Lock()
	defer state.write.Unlock()
	return regroupWriter{system: system, state: state, plannedAt: state.correctionRevision}
}

type regroupWriter struct {
	system    System[Principal]
	state     *ledgerState
	plannedAt uint64
}

func (writer regroupWriter) transaction(ctx context.Context, work func(*SystemTx[Principal]) error) error {
	writer.state.write.Lock()
	defer writer.state.write.Unlock()
	if writer.plannedAt != writer.state.correctionRevision {
		return errLedgerCorrectionChanged
	}
	return writer.system.Transaction(ctx, work, golem.RetryConflicts(syncConflictRetries))
}

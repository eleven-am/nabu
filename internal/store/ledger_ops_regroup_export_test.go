package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

var LockLedgerOf = lockLedgerOf

var HolderNamesOf = holderNamesOf

func EnqueueRegroup(ctx context.Context, tx jobEnqueuer, userID golem.UUID) error {
	return enqueueRegroup(ctx, tx, userID, 0)
}

var ErrLedgerCorrectionChanged = errLedgerCorrectionChanged

func PlanLedgerRegroup(ctx context.Context, system System[Principal], userID golem.UUID) (func() error, error) {
	writer, err := newRegroupWriter(ctx, system, userID)
	if err != nil {
		return nil, err
	}
	plan, err := prepareRegroup(ctx, system, userID)
	if err != nil {
		return nil, err
	}
	return func() error {
		_, err := plan.write(ctx, writer)
		return err
	}, nil
}

func RunRegroupBatch(ctx context.Context, system System[Principal], userID golem.UUID, write func(*SystemTx[Principal]) error) error {
	writer, err := newRegroupWriter(ctx, system, userID)
	if err != nil {
		return err
	}
	return writer.transaction(ctx, write)
}

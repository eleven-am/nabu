package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

var LockLedgerOf = lockLedgerOf

var HolderNamesOf = holderNamesOf

var EnqueueRegroup = enqueueRegroup

var ErrLedgerCorrectionChanged = errLedgerCorrectionChanged

func PlanLedgerRegroup(ctx context.Context, system System[Principal], userID golem.UUID) (func() error, error) {
	writer := ledgerStateOf(userID).regroupWriter(system)
	plan, _, err := prepareRegroup(ctx, system, userID, leavePayeeKeyChanges)
	if err != nil {
		return nil, err
	}
	return func() error {
		_, err := plan.write(ctx, writer)
		return err
	}, nil
}

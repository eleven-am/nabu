package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func SamePayeeOutsideItsOperation(ctx context.Context, caller *Caller[Principal], userID golem.UUID, args SamePayeeArgs) error {
	change, err := samePayeeChange(ctx, args)
	return applyOutsideItsOperation(ctx, caller, userID, change, err)
}

func NotSamePayeeOutsideItsOperation(ctx context.Context, caller *Caller[Principal], userID golem.UUID, args NotSamePayeeArgs) error {
	change, err := notSamePayeeChange(ctx, args)
	return applyOutsideItsOperation(ctx, caller, userID, change, err)
}

func applyOutsideItsOperation(ctx context.Context, caller *Caller[Principal], userID golem.UUID, change ledgerChange, err error) error {
	if err != nil {
		return err
	}
	return caller.Transaction(ctx, func(tx *CallerTx[Principal]) error { return change(tx, userID) })
}

package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// runInWriteTransaction joins an admitted MCP write or opens a standalone transaction.
// Only the owner of the outer transaction may retry it.
func runInWriteTransaction(ctx context.Context, caller *Caller[Principal], write func(context.Context, *CallerTx[Principal]) error, options ...golem.TransactionOption) (bool, error) {
	if joined, err := caller.JoinMCPTransaction(ctx, write); joined || err != nil {
		return joined, err
	}
	return false, caller.Transaction(ctx, func(tx *CallerTx[Principal]) error { return write(ctx, tx) }, options...)
}

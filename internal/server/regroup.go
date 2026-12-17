package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/eleven-am/nabu/internal/store"
)

func (p *process) regroupEveryLedger(ctx context.Context) error {
	regroupLedgers(ctx, p.log, func(ctx context.Context) (int, store.LedgerRegroup, error) {
		return store.RegroupEveryUser(ctx, p.app.System())
	})
	return nil
}

func regroupLedgers(ctx context.Context, log *slog.Logger, regroupEveryUser func(context.Context) (int, store.LedgerRegroup, error)) {
	started := time.Now()
	users, written, err := regroupEveryUser(ctx)
	if err != nil && ctx.Err() == nil {
		log.ErrorContext(ctx, "regrouping the ledger at startup failed", "users", users, "error", err)
		return
	}
	if err == nil {
		log.InfoContext(ctx, "regrouped the ledger at startup", "users", users, "rowsWritten", written.Written(),
			"eventsInserted", written.Inserted, "eventsUpdated", written.Updated, "eventsRemoved", written.Removed, "recordsRelinked", written.Relinked, "recordsMerged", written.Merged,
			"duration", time.Since(started).String())
	}
}

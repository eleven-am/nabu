package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

func WriteEventOf(ctx context.Context, system System[Principal], userID golem.UUID, kind EventKind, status RecordStatus, doubt EventDoubt, amount ledger.Amount) (golem.UUID, error) {
	date, err := golem.ParseDate("2026-11-01")
	if err != nil {
		return golem.UUID{}, err
	}
	var id golem.UUID
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		id, err = insertEvent(ctx, tx, userID, eventRow{
			kind: kind, moveKind: MoveNone, date: date, amount: amount, currency: "EUR", direction: DirectionDebit,
			accountID: userID, faceRecordID: golem.NewUUID([16]byte{1}),
			payeeKey: "grid", category: uncategorised, groupedBy: GroupedByOtherMoneyOut, doubt: doubt, status: status,
		})
		return err
	})
	return id, err
}

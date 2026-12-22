package store

import (
	"context"
	"maps"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

func handOverVanishedPendingLines(ctx context.Context, system System[Principal], userID, accountID golem.UUID, fetch RecordFetch) error {
	unlock := lockLedgerOf(userID)
	defer unlock()
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		held, err := vanishedPendingLinesHoldingUserData(ctx, tx, userID, accountID, fetch)
		if err != nil || len(held) == 0 {
			return err
		}
		book, err := loadLedgerBook(ctx, tx, userID)
		if err != nil {
			return err
		}
		successors := ledger.BookedSuccessors(book.input, held)
		ids := uuidParser{}
		for _, pending := range slices.Sorted(maps.Keys(successors)) {
			handover := lineHandover{from: ids.parse(pending), to: ids.parse(successors[pending])}
			if ids.err != nil {
				return ids.err
			}
			if err := carryUserData(ctx, tx, userID, handover); err != nil {
				return err
			}
		}
		return nil
	}, golem.RetryConflicts(syncConflictRetries))
}

func vanishedPendingLinesHoldingUserData(ctx context.Context, tx *SystemTx[Principal], userID, accountID golem.UUID, fetch RecordFetch) ([]string, error) {
	rows, err := tx.Records.FindMany(ctx,
		Records.Where(golem.And(Records.AccountID.Eq(accountID), Records.Status.Eq(RecordPending), Records.GoneAt.IsNotNull(), fetch.covers())),
		Records.Select(Records.ID),
	)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	gone := make([]golem.UUID, len(rows))
	for i, row := range rows {
		if gone[i], err = bankingValue(row, Records.ID); err != nil {
			return nil, err
		}
	}
	corrections, err := tx.Corrections.FindMany(ctx,
		Corrections.Where(Corrections.UserID.Eq(userID).And(golem.Or(Corrections.RecordID.In(gone...), Corrections.OtherRecordID.In(gone...)))),
		Corrections.Select(Corrections.RecordID, Corrections.OtherRecordID))
	if err != nil {
		return nil, err
	}
	members, err := tx.TabMembers.FindMany(ctx,
		TabMembers.Where(TabMembers.UserID.Eq(userID).And(TabMembers.RecordID.In(gone...))),
		TabMembers.Select(TabMembers.RecordID))
	if err != nil {
		return nil, err
	}
	holding := map[golem.UUID]bool{}
	for _, row := range corrections {
		fields := rowFields[Correction]{row: row}
		holding[required(&fields, Corrections.RecordID)] = true
		if other := optional(&fields, Corrections.OtherRecordID); other.Valid {
			holding[other.Value] = true
		}
		if fields.err != nil {
			return nil, fields.err
		}
	}
	for _, row := range members {
		recordID, err := bankingValue(row, TabMembers.RecordID)
		if err != nil {
			return nil, err
		}
		holding[recordID] = true
	}
	var held []string
	for _, id := range gone {
		if holding[id] {
			held = append(held, id.String())
		}
	}
	return held, nil
}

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
		possible, err := anyBookedCandidate(ctx, tx, userID, held)
		if err != nil || !possible {
			return err
		}
		book, err := loadLedgerBook(ctx, tx, userID)
		if err != nil {
			return err
		}
		successors := ledger.BookedSuccessors(book.input, uuidTexts(held))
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

func vanishedPendingLinesHoldingUserData(ctx context.Context, tx *SystemTx[Principal], userID, accountID golem.UUID, fetch RecordFetch) ([]golem.UUID, error) {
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
	return slices.DeleteFunc(gone, func(id golem.UUID) bool { return !holding[id] }), nil
}

func uuidTexts(ids []golem.UUID) []string {
	texts := make([]string, len(ids))
	for i, id := range ids {
		texts[i] = id.String()
	}
	return texts
}

func anyBookedCandidate(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pendingIDs []golem.UUID) (bool, error) {
	rows, err := tx.Records.FindMany(ctx, Records.Where(Records.ID.In(pendingIDs...)),
		Records.Select(Records.Amount, Records.Direction, Records.EffectiveDate))
	if err != nil {
		return false, err
	}
	candidates := make([]golem.Predicate[Record], len(rows))
	for i, row := range rows {
		fields := rowFields[Record]{row: row}
		amount := required(&fields, Records.Amount)
		direction := required(&fields, Records.Direction)
		from := required(&fields, Records.EffectiveDate)
		if fields.err != nil {
			return false, fields.err
		}
		until, err := golem.DateFromTime(dayOf(from).AddDate(0, 0, ledger.PendingTwinDays))
		if err != nil {
			return false, err
		}
		candidates[i] = golem.And(Records.Amount.Eq(amount), Records.Direction.Eq(direction), Records.EffectiveDate.GTE(from), Records.EffectiveDate.LTE(until))
	}
	_, found, err := tx.Records.FindFirst(ctx,
		Records.Where(golem.And(Records.UserID.Eq(userID), Records.Status.Eq(RecordBooked), golem.Or(candidates...))),
		Records.Select(Records.ID))
	return found, err
}

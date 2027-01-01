package store

import (
	"context"
	"maps"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

// handOverVanishedPendingLines runs at the end of IngestRecords, after retireVanishedPendingRecords,
// once a fetch of the account finished with no unmapped pending lines. It moves the user's corrections
// and tab memberships from a pending record that the bank no longer returns to the booked record that
// replaced it.
// It considers the account's pending records that are marked gone inside the fetch window and still
// carry user data (see vanishedPendingLinesHoldingUserData). It returns early, without loading the
// ledger, when none exist or when no booked record could be a twin (anyBookedCandidate). Otherwise it
// loads the user's ledger and asks ledger.BookedSuccessors for each pending record's booked twin;
// pending records with no twin keep their data.
// For every pair found, in sorted order of pending record ID, carryUserData moves the data to the
// twin. The pending record itself is never deleted or changed here.
// All moves run in one transaction, serialised per user by the ledger lock and retried on write
// conflicts. It fails on a storage error or when a record ID cannot be parsed, in which case nothing
// is moved.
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

// vanishedPendingLinesHoldingUserData returns the IDs of the account's pending records that are marked
// gone within the fetch window and that the user has data on: a correction naming the record as either
// side of a pair, or a tab membership. It only reads.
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
		if gone[i], err = selectedValue(row, Records.ID); err != nil {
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
		recordID, err := selectedValue(row, TabMembers.RecordID)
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

// anyBookedCandidate reports whether the user has at least one booked record with the same amount and
// direction as one of pendingIDs and an effective date from the pending record's date up to
// ledger.PendingTwinDays later. It is a cheap pre-check that lets the caller skip loading the whole
// ledger; a true result does not confirm a twin. It only reads.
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

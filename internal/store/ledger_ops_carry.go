package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

type lineHandover struct {
	from golem.UUID
	to   golem.UUID
}

func carryUserData(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, handover lineHandover) error {
	if err := moveCorrections(ctx, tx, userID, handover); err != nil {
		return err
	}
	return moveTabMemberships(ctx, tx, userID, handover)
}

type pairCorrection struct {
	recordID golem.UUID
	kind     CorrectionKind
	other    golem.Null[golem.UUID]
	account  golem.Null[golem.UUID]
	category golem.Null[golem.UUID]
}

func (correction pairCorrection) carried(handover lineHandover) pairCorrection {
	if correction.recordID == handover.from {
		correction.recordID = handover.to
	}
	if correction.other.Valid && correction.other.Value == handover.from {
		correction.other.Value = handover.to
	}
	return correction
}

func (correction pairCorrection) overrides(existing pairCorrection) bool {
	if correction.recordID != existing.recordID {
		return false
	}
	switch correction.kind {
	case CorrectionTogether, CorrectionApart:
		return (existing.kind == CorrectionTogether || existing.kind == CorrectionApart) && (existing.other == correction.other || !existing.other.Valid || !correction.other.Valid)
	case CorrectionCategory:
		return existing.kind == CorrectionCategory
	}
	return slices.Contains(replacedByMarking[existing.kind], correction.kind)
}

func moveCorrections(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, handover lineHandover) error {
	touching := golem.Or(Corrections.RecordID.Eq(handover.from), Corrections.OtherRecordID.Eq(handover.from))
	rows, err := tx.Corrections.FindMany(ctx,
		Corrections.Where(Corrections.UserID.Eq(userID).And(golem.Or(touching, Corrections.RecordID.Eq(handover.to), Corrections.OtherRecordID.Eq(handover.to)))),
		Corrections.OrderBy(Corrections.CreatedAt.Asc(), Corrections.ID.Asc()),
		Corrections.Select(Corrections.RecordID, Corrections.Kind, Corrections.OtherRecordID, Corrections.AccountID, Corrections.CategoryID))
	if err != nil {
		return err
	}
	var kept, moving []pairCorrection
	for _, row := range rows {
		correction, err := pairCorrectionOf(row)
		if err != nil {
			return err
		}
		if correction.recordID == handover.from || (correction.other.Valid && correction.other.Value == handover.from) {
			moving = append(moving, correction.carried(handover))
		} else {
			kept = append(kept, correction)
		}
	}
	for _, correction := range moving {
		if correction.other.Valid && correction.other.Value == correction.recordID {
			continue
		}
		if slices.ContainsFunc(kept, correction.overrides) {
			continue
		}
		if err := createPairCorrection(ctx, tx, userID, correction); err != nil {
			return err
		}
		kept = append(kept, correction)
	}
	_, err = tx.Corrections.DeleteMany(ctx, Corrections.UserID.Eq(userID).And(touching))
	return err
}

func pairCorrectionOf(row golem.Row[Correction]) (pairCorrection, error) {
	fields := rowFields[Correction]{row: row}
	correction := pairCorrection{
		recordID: required(&fields, Corrections.RecordID),
		kind:     required(&fields, Corrections.Kind),
		other:    optional(&fields, Corrections.OtherRecordID),
		account:  optional(&fields, Corrections.AccountID),
		category: optional(&fields, Corrections.CategoryID),
	}
	return correction, fields.err
}

func createPairCorrection(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, correction pairCorrection) error {
	values := []golem.CreateValue[Correction]{
		Corrections.UserID.Create(userID),
		Corrections.RecordID.Create(correction.recordID),
		Corrections.Kind.Create(correction.kind),
	}
	if correction.other.Valid {
		values = append(values, Corrections.OtherRecordID.Create(correction.other.Value))
	}
	if correction.account.Valid {
		values = append(values, Corrections.AccountID.Create(correction.account.Value))
	}
	if correction.category.Valid {
		values = append(values, Corrections.CategoryID.Create(correction.category.Value))
	}
	_, err := tx.Corrections.Create(ctx, Corrections.Create(values...))
	return err
}

func moveTabMemberships(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, handover lineHandover) error {
	rows, err := tx.TabMembers.FindMany(ctx,
		TabMembers.Where(TabMembers.UserID.Eq(userID).And(TabMembers.RecordID.In(handover.to, handover.from))),
		TabMembers.Select(TabMembers.TabID, TabMembers.RecordID))
	if err != nil {
		return err
	}
	keptTabs := map[golem.UUID]bool{}
	var repeatedTabs []golem.UUID
	for _, row := range rows {
		fields := rowFields[TabMember]{row: row}
		tabID := required(&fields, TabMembers.TabID)
		recordID := required(&fields, TabMembers.RecordID)
		if fields.err != nil {
			return fields.err
		}
		if recordID == handover.to {
			keptTabs[tabID] = true
		} else {
			repeatedTabs = append(repeatedTabs, tabID)
		}
	}
	for _, tabID := range repeatedTabs {
		if keptTabs[tabID] {
			continue
		}
		if _, err := tx.TabMembers.Create(ctx, TabMembers.Create(
			TabMembers.UserID.Create(userID), TabMembers.TabID.Create(tabID), TabMembers.RecordID.Create(handover.to),
		)); err != nil {
			return err
		}
	}
	_, err = tx.TabMembers.DeleteMany(ctx, TabMembers.UserID.Eq(userID).And(TabMembers.RecordID.Eq(handover.from)))
	return err
}

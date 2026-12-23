package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// lineHandover names two records of one bank line: from is the record being retired and to is the
// record that inherits the user's data.
type lineHandover struct {
	from golem.UUID
	to   golem.UUID
}

// carryUserData moves the user's corrections and tab memberships from handover.from to handover.to,
// inside the caller's transaction. Afterwards no correction or tab membership of the user refers to
// the from record. It does not delete the from record, which stays the caller's decision. Both the
// pending-to-booked handover and the moved-identifier merge use it.
func carryUserData(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, handover lineHandover) error {
	if err := moveCorrections(ctx, tx, userID, handover); err != nil {
		return err
	}
	return moveTabMemberships(ctx, tx, userID, handover)
}

// pairCorrection holds the fields of a correction that give it meaning: the record, its kind, the
// other record of a together or apart pair, and the optional account and category it names.
type pairCorrection struct {
	recordID golem.UUID
	kind     CorrectionKind
	other    golem.Null[golem.UUID]
	account  golem.Null[golem.UUID]
	category golem.Null[golem.UUID]
}

// carried returns the correction with handover.from replaced by handover.to wherever it names the
// record or its pair partner.
func (correction pairCorrection) carried(handover lineHandover) pairCorrection {
	if correction.recordID == handover.from {
		correction.recordID = handover.to
	}
	if correction.other.Valid && correction.other.Value == handover.from {
		correction.other.Value = handover.to
	}
	return correction
}

// overrides reports whether the correction conflicts with existing, a correction already on the
// destination record, so that the destination's own correction wins. It is false for corrections on
// different records. Together and apart corrections conflict with each other when their other records
// are equal or either has none. Category corrections conflict with category corrections. Every other
// kind conflicts when the replacedByMarking table lists its kind for the existing correction's kind.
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

// moveCorrections re-points the user's corrections from handover.from to handover.to. It reads the
// user's corrections that touch either record, oldest first. Those naming the from record, as the
// record or as the pair partner, are carried to the to record; those already on the to record are
// kept.
// A carried correction is dropped when it would pair a record with itself or when it conflicts with a
// kept or already carried correction (overrides); every other one is created again as a new correction
// of the user. Finally every correction touching the from record is deleted. It must run inside a
// transaction.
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

// pairCorrectionOf reads the fields of a pairCorrection from a correction row, failing when a required
// column was not selected.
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

// createPairCorrection creates a correction of the user from correction, setting the other record,
// account and category only when present.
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

// moveTabMemberships moves the user's tab memberships from handover.from to handover.to. For each tab
// that holds the from record and not yet the to record, the to record is added to the tab. Every
// membership of the from record is then deleted. It must run inside a transaction.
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

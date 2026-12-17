package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

type movedIDPair struct {
	kept     golem.UUID
	repeated golem.UUID
}

type bankLineIdentity struct {
	accountID     golem.UUID
	bankID        string
	amount        string
	currency      string
	direction     Direction
	effectiveDate golem.Date
}

type singleIDRecord struct {
	id       golem.UUID
	identity bankLineIdentity
	inEntry  bool
}

var singleIDRecordColumns = []golem.Selection[Record]{
	Records.ID, Records.AccountID, Records.EntryReference, Records.TransactionID,
	Records.Amount, Records.Currency, Records.Direction, Records.EffectiveDate,
}

func mergeRecordsWhoseBankIDMoved(ctx context.Context, system System[Principal], userID golem.UUID) (int32, error) {
	unlock := lockLedgerOf(userID)
	defer unlock()
	var merged int32
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		pairs, err := movedIDPairsOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		for _, pair := range pairs {
			if err := mergeMovedIDPair(ctx, tx, userID, pair); err != nil {
				return err
			}
		}
		merged = int32(len(pairs))
		return nil
	}, golem.RetryConflicts(syncConflictRetries))
	return merged, err
}

func movedIDPairsOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) ([]movedIDPair, error) {
	byTransactionID := map[bankLineIdentity]golem.UUID{}
	var byEntryReference []singleIDRecord
	err := forEachPage(
		ledgerPageSize,
		func(after []golem.ReadOption[Record]) ([]golem.Row[Record], error) {
			return tx.Records.FindMany(ctx, append([]golem.ReadOption[Record]{
				Records.Where(golem.And(Records.UserID.Eq(userID), Records.GoneAt.IsNull(), golem.Or(Records.EntryReference.Eq(""), Records.TransactionID.Eq("")))),
				Records.OrderBy(Records.ID.Asc()), Records.Take(ledgerPageSize), Records.Select(singleIDRecordColumns...),
			}, after...)...)
		},
		func(row golem.Row[Record]) (golem.UUID, error) { return bankingValue(row, Records.ID) },
		Records.ByID.Value,
		func(page []golem.Row[Record]) error {
			for _, row := range page {
				record, ok, err := singleIDRecordOf(row)
				if err != nil {
					return err
				}
				switch {
				case !ok:
				case record.inEntry:
					byEntryReference = append(byEntryReference, record)
				default:
					byTransactionID[record.identity] = record.id
				}
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	var pairs []movedIDPair
	for _, record := range byEntryReference {
		if kept, found := byTransactionID[record.identity]; found {
			pairs = append(pairs, movedIDPair{kept: kept, repeated: record.id})
		}
	}
	return pairs, nil
}

func singleIDRecordOf(row golem.Row[Record]) (singleIDRecord, bool, error) {
	fields := rowFields[Record]{row: row}
	id := required(&fields, Records.ID)
	entryReference := required(&fields, Records.EntryReference)
	transactionID := required(&fields, Records.TransactionID)
	identity := bankLineIdentity{
		accountID:     required(&fields, Records.AccountID),
		amount:        required(&fields, Records.Amount).String(),
		currency:      required(&fields, Records.Currency),
		direction:     required(&fields, Records.Direction),
		effectiveDate: required(&fields, Records.EffectiveDate),
	}
	if fields.err != nil {
		return singleIDRecord{}, false, fields.err
	}
	switch {
	case entryReference != "" && transactionID == "":
		identity.bankID = entryReference
		return singleIDRecord{id: id, identity: identity, inEntry: true}, true, nil
	case transactionID != "" && entryReference == "":
		identity.bankID = transactionID
		return singleIDRecord{id: id, identity: identity}, true, nil
	}
	return singleIDRecord{}, false, nil
}

func mergeMovedIDPair(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pair movedIDPair) error {
	if err := moveCorrections(ctx, tx, userID, pair); err != nil {
		return err
	}
	if err := moveTabMemberships(ctx, tx, userID, pair); err != nil {
		return err
	}
	_, err := tx.Records.DeleteMany(ctx, Records.ID.Eq(pair.repeated))
	return err
}

type pairCorrection struct {
	recordID golem.UUID
	kind     CorrectionKind
	other    golem.Null[golem.UUID]
	account  golem.Null[golem.UUID]
	category golem.Null[golem.UUID]
}

func (correction pairCorrection) onKeptLine(pair movedIDPair) pairCorrection {
	if correction.recordID == pair.repeated {
		correction.recordID = pair.kept
	}
	if correction.other.Valid && correction.other.Value == pair.repeated {
		correction.other.Value = pair.kept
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

func moveCorrections(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pair movedIDPair) error {
	touching := golem.Or(Corrections.RecordID.Eq(pair.repeated), Corrections.OtherRecordID.Eq(pair.repeated))
	rows, err := tx.Corrections.FindMany(ctx,
		Corrections.Where(Corrections.UserID.Eq(userID).And(golem.Or(touching, Corrections.RecordID.Eq(pair.kept), Corrections.OtherRecordID.Eq(pair.kept)))),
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
		if correction.recordID == pair.repeated || (correction.other.Valid && correction.other.Value == pair.repeated) {
			moving = append(moving, correction.onKeptLine(pair))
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

func moveTabMemberships(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pair movedIDPair) error {
	rows, err := tx.TabMembers.FindMany(ctx,
		TabMembers.Where(TabMembers.UserID.Eq(userID).And(TabMembers.RecordID.In(pair.kept, pair.repeated))),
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
		if recordID == pair.kept {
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
			TabMembers.UserID.Create(userID), TabMembers.TabID.Create(tabID), TabMembers.RecordID.Create(pair.kept),
		)); err != nil {
			return err
		}
	}
	return nil
}

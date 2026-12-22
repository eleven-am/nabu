package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

type bankLineFacts struct {
	amount        ledger.Amount
	currency      string
	direction     Direction
	effectiveDate golem.Date
}

func bankLineFactsOf(amount golem.Decimal, currency string, direction Direction, effectiveDate golem.Date) (bankLineFacts, error) {
	parsed, err := ledger.ParseAmount(amount.String())
	return bankLineFacts{amount: parsed, currency: currency, direction: direction, effectiveDate: effectiveDate}, err
}

type bankIDLine struct {
	bankID string
	facts  bankLineFacts
}

type singleIDLine struct {
	line    bankIDLine
	inEntry bool
}

func singleIDLineOf(entryReference, transactionID string, facts bankLineFacts) (singleIDLine, bool) {
	switch {
	case entryReference != "" && transactionID == "":
		return singleIDLine{line: bankIDLine{bankID: entryReference, facts: facts}, inEntry: true}, true
	case transactionID != "" && entryReference == "":
		return singleIDLine{line: bankIDLine{bankID: transactionID, facts: facts}}, true
	}
	return singleIDLine{}, false
}

func (line singleIDLine) isSameLineWithItsIDMoved(other singleIDLine) bool {
	return line.line == other.line && line.inEntry != other.inEntry
}

type movedIDKey struct {
	accountID golem.UUID
	line      bankIDLine
}

type singleIDRecord struct {
	id        golem.UUID
	accountID golem.UUID
	line      singleIDLine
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

func movedIDPairsOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) ([]lineHandover, error) {
	byTransactionID := map[movedIDKey]singleIDRecord{}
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
				case record.line.inEntry:
					byEntryReference = append(byEntryReference, record)
				default:
					byTransactionID[movedIDKey{accountID: record.accountID, line: record.line.line}] = record
				}
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	var pairs []lineHandover
	for _, record := range byEntryReference {
		kept, found := byTransactionID[movedIDKey{accountID: record.accountID, line: record.line.line}]
		if found && record.line.isSameLineWithItsIDMoved(kept.line) {
			pairs = append(pairs, lineHandover{from: record.id, to: kept.id})
		}
	}
	return pairs, nil
}

func singleIDRecordOf(row golem.Row[Record]) (singleIDRecord, bool, error) {
	fields := rowFields[Record]{row: row}
	id := required(&fields, Records.ID)
	accountID := required(&fields, Records.AccountID)
	entryReference := required(&fields, Records.EntryReference)
	transactionID := required(&fields, Records.TransactionID)
	amount := required(&fields, Records.Amount)
	currency := required(&fields, Records.Currency)
	direction := required(&fields, Records.Direction)
	effectiveDate := required(&fields, Records.EffectiveDate)
	if fields.err != nil {
		return singleIDRecord{}, false, fields.err
	}
	facts, err := bankLineFactsOf(amount, currency, direction, effectiveDate)
	if err != nil {
		return singleIDRecord{}, false, err
	}
	line, single := singleIDLineOf(entryReference, transactionID, facts)
	return singleIDRecord{id: id, accountID: accountID, line: line}, single, nil
}

func mergeMovedIDPair(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pair lineHandover) error {
	if err := carryUserData(ctx, tx, userID, pair); err != nil {
		return err
	}
	_, err := tx.Records.DeleteMany(ctx, Records.ID.Eq(pair.from))
	return err
}

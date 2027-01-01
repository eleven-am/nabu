package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

// bankLineFacts is what describes a bank line apart from its identifiers: amount, currency, direction
// and effective date. Two stored records with equal facts and the same bank identifier text are the
// same line.
type bankLineFacts struct {
	amount        ledger.Amount
	currency      string
	direction     Direction
	effectiveDate golem.Date
}

// bankLineFactsOf builds the facts of a line, parsing the decimal amount into a ledger amount. It
// fails when the amount cannot be parsed.
func bankLineFactsOf(amount golem.Decimal, currency string, direction Direction, effectiveDate golem.Date) (bankLineFacts, error) {
	parsed, err := ledger.ParseAmount(amount.String())
	return bankLineFacts{amount: parsed, currency: currency, direction: direction, effectiveDate: effectiveDate}, err
}

// bankIDLine is a bank-assigned identifier together with the facts of the line it identifies.
type bankIDLine struct {
	bankID string
	facts  bankLineFacts
}

// singleIDLine is a bank line carrying exactly one of the two bank identifiers. inEntry is true when
// that identifier is the entry reference and false when it is the transaction ID.
type singleIDLine struct {
	line    bankIDLine
	inEntry bool
}

// singleIDLineOf returns the line for a record that has exactly one of entryReference and
// transactionID set, and false for a record with both or neither.
func singleIDLineOf(entryReference, transactionID string, facts bankLineFacts) (singleIDLine, bool) {
	switch {
	case entryReference != "" && transactionID == "":
		return singleIDLine{line: bankIDLine{bankID: entryReference, facts: facts}, inEntry: true}, true
	case transactionID != "" && entryReference == "":
		return singleIDLine{line: bankIDLine{bankID: transactionID, facts: facts}}, true
	}
	return singleIDLine{}, false
}

// isSameLineWithItsIDMoved reports whether the two lines have the same identifier text and facts but
// hold the identifier in different fields, which is how a bank moving its identifier between the entry
// reference and the transaction ID shows up in stored records.
func (line singleIDLine) isSameLineWithItsIDMoved(other singleIDLine) bool {
	return line.line == other.line && line.inEntry != other.inEntry
}

// movedIDKey identifies a line within one account, so that records of different accounts are never
// paired.
type movedIDKey struct {
	accountID golem.UUID
	line      bankIDLine
}

// singleIDRecord is a stored record that has exactly one bank identifier, with the facts needed to
// pair it.
type singleIDRecord struct {
	id        golem.UUID
	accountID golem.UUID
	line      singleIDLine
}

// singleIDRecordColumns are the record columns that singleIDRecordOf reads.
var singleIDRecordColumns = []golem.Selection[Record]{
	Records.ID, Records.AccountID, Records.EntryReference, Records.TransactionID,
	Records.Amount, Records.Currency, Records.Direction, Records.EffectiveDate,
}

// mergeRecordsWhoseBankIDMoved collapses a bank line that was stored twice because the bank moved its
// identifier from the entry reference field to the transaction ID field. RegroupEveryUser runs it for
// each user before the payee merge and the regroup.
// Within one transaction, serialised per user by the ledger lock and retried on write conflicts, it
// finds each such pair among the user's live records (movedIDPairsOf). For every pair it moves the
// user's corrections and tab memberships from the entry-reference record to the transaction-ID record
// and deletes the entry-reference record (mergeMovedIDPair). It returns the number of pairs merged and
// fails, with nothing merged, on a storage or parsing error. Events are not rewritten here; the
// regroup that follows recomputes them.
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

// movedIDPairsOf finds the user's live records, not marked gone, that carry exactly one bank
// identifier, and pairs each entry-reference record with the transaction-ID record of the same account
// that has the same identifier text and facts. In each pair from is the entry-reference record, which
// is to be retired, and to is the transaction-ID record, which is kept. It only reads, page by page.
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
		func(row golem.Row[Record]) (golem.UUID, error) { return selectedValue(row, Records.ID) },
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

// singleIDRecordOf converts a row selected with singleIDRecordColumns. The boolean is false when the
// record has both or neither identifier, so it cannot be part of a moved identifier pair. It fails on
// a missing column or an unparsable amount.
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

// mergeMovedIDPair moves the user's data from pair.from to pair.to with carryUserData and then deletes
// the pair.from record. It must run inside a transaction.
func mergeMovedIDPair(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, pair lineHandover) error {
	if err := carryUserData(ctx, tx, userID, pair); err != nil {
		return err
	}
	_, err := tx.Records.DeleteMany(ctx, Records.ID.Eq(pair.from))
	return err
}

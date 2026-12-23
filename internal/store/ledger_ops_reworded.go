package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

// rewordedKey identifies a booked line independently of its wording: its booking date, its value date
// and its facts. A bank that rewords a line's text changes its fingerprint identity but not this key.
type rewordedKey struct {
	booking golem.Null[golem.Date]
	value   golem.Null[golem.Date]
	facts   bankLineFacts
}

// mayBeReworded reports whether the record is booked and keyed by a fingerprint of its content, that
// is, it has neither an entry reference nor a transaction ID. Only such a line can be the reworded
// version of a stored one.
func mayBeReworded(record banking.IdentifiedRecord) bool {
	_, _, keyedByFingerprint := banking.FingerprintOfKey(record.IdentityKey)
	return keyedByFingerprint && record.Status == banking.RecordBooked
}

// rewordedKeyOf returns the key of a fetched record, failing when its direction or amount cannot be
// parsed.
func rewordedKeyOf(record banking.IdentifiedRecord) (rewordedKey, error) {
	facts, err := recordFactsOf(record)
	return rewordedKey{booking: record.BookingDate, value: record.ValueDate, facts: facts}, err
}

// placeRewordableLines stores the booked fingerprint-keyed lines that IngestRecords found no stored
// record for (unplaced). IngestRecords calls it on every fetch after all chunks are stored, but it has
// lines to place only when the fetch had no unmapped lines, because storeRecordChunk holds back
// rewordable lines only then.
// A line is treated as the reworded version of a stored one, and that record is updated in place, when
// exactly one live booked fingerprint-keyed record of the account inside the fetch window, not
// returned by this fetch, has the same rewordedKey, and exactly one unplaced line has that key. Every
// other line is inserted as a new record. It returns how many records were updated and inserted.
// All of it runs in one transaction retried on write conflicts; the counts restart on each attempt.
// With nothing unplaced it does nothing and returns zero counts.
func placeRewordableLines(ctx context.Context, system System[Principal], userID, accountID golem.UUID, unplaced []banking.IdentifiedRecord, returned map[golem.UUID]struct{}, fetch RecordFetch) (RecordIngest, error) {
	if len(unplaced) == 0 {
		return RecordIngest{}, nil
	}
	var ingest RecordIngest
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		ingest = RecordIngest{}
		missing, err := missingFingerprintLines(ctx, tx, accountID, returned, fetch)
		if err != nil {
			return err
		}
		keys := make([]rewordedKey, len(unplaced))
		claims := map[rewordedKey]int{}
		for i, record := range unplaced {
			if keys[i], err = rewordedKeyOf(record); err != nil {
				return err
			}
			claims[keys[i]]++
		}
		for i, record := range unplaced {
			if same := missing[keys[i]]; len(same) == 1 && claims[keys[i]] == 1 {
				if _, err := updateRecord(ctx, tx, same[0], record); err != nil {
					return err
				}
				ingest.Updated++
				continue
			}
			if _, err := insertRecord(ctx, tx, userID, accountID, record); err != nil {
				return err
			}
			ingest.Inserted++
		}
		return nil
	}, golem.RetryConflicts(syncConflictRetries))
	if err != nil {
		return RecordIngest{}, err
	}
	return ingest, nil
}

// missingFingerprintLines returns, grouped by rewordedKey, the IDs of the account's live booked
// records that are keyed by fingerprint, lie inside the fetch window and were not returned by the
// fetch. They are the stored lines a reworded fetched line may replace. It only reads.
func missingFingerprintLines(ctx context.Context, tx *SystemTx[Principal], accountID golem.UUID, returned map[golem.UUID]struct{}, fetch RecordFetch) (map[rewordedKey][]golem.UUID, error) {
	rows, err := tx.Records.FindMany(ctx,
		Records.Where(golem.And(Records.AccountID.Eq(accountID), Records.Status.Eq(RecordBooked), Records.GoneAt.IsNull(),
			Records.EntryReference.Eq(""), Records.TransactionID.Eq(""), fetch.covers())),
		Records.Select(Records.ID, Records.IdentityKey, Records.BookingDate, Records.ValueDate,
			Records.Amount, Records.Currency, Records.Direction, Records.EffectiveDate),
	)
	if err != nil {
		return nil, err
	}
	missing := map[rewordedKey][]golem.UUID{}
	for _, row := range rows {
		fields := rowFields[Record]{row: row}
		id := required(&fields, Records.ID)
		identityKey := required(&fields, Records.IdentityKey)
		booking := optional(&fields, Records.BookingDate)
		value := optional(&fields, Records.ValueDate)
		if fields.err != nil {
			return nil, fields.err
		}
		facts, err := rowFactsOf(row)
		if err != nil {
			return nil, err
		}
		_, _, keyedByFingerprint := banking.FingerprintOfKey(identityKey)
		if _, stillReturned := returned[id]; stillReturned || !keyedByFingerprint {
			continue
		}
		key := rewordedKey{booking: booking, value: value, facts: facts}
		missing[key] = append(missing[key], id)
	}
	return missing, nil
}

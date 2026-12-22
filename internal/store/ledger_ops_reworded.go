package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

type rewordedKey struct {
	booking golem.Null[golem.Date]
	value   golem.Null[golem.Date]
	facts   bankLineFacts
}

func mayBeReworded(record banking.IdentifiedRecord) bool {
	_, _, keyedByFingerprint := banking.FingerprintOfKey(record.IdentityKey)
	return keyedByFingerprint && record.Status == banking.RecordBooked
}

func rewordedKeyOf(record banking.IdentifiedRecord) (rewordedKey, error) {
	facts, err := recordFactsOf(record)
	return rewordedKey{booking: record.BookingDate, value: record.ValueDate, facts: facts}, err
}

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

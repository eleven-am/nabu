package store

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

// RecordIngest counts what one ingestion of a bank fetch did to an account's records.
// Inserted and Updated are rows written, Retired is the number of pending rows marked gone
// because the bank no longer returned them, and Duplicates is the number of fetched entries
// dropped because the same bank line appeared more than once in the fetch.
type RecordIngest struct {
	Inserted   int32
	Updated    int32
	Retired    int32
	Duplicates int32
}

// RecordFetch is one account's fetched and mapped bank lines together with what the fetch
// could not cover. Records are the mapped lines; Unmapped counts entries that could not be
// mapped at all and UnmappedPending counts the unmapped ones that were pending. ObservedAt is
// the time the fetch was taken and becomes the gone time of retired lines. WindowStart, when
// set, is the first effective date the fetch covered; lines older than it are never retired.
// When it is unset the fetch covered the whole history.
type RecordFetch struct {
	Records         []banking.MappedRecord
	Unmapped        int32
	UnmappedPending int32
	ObservedAt      time.Time
	WindowStart     golem.Null[golem.Date]
}

// covers is the predicate selecting stored records inside the fetch window: every record when
// WindowStart is unset, otherwise those whose effective date is on or after WindowStart.
func (fetch RecordFetch) covers() golem.Predicate[Record] {
	if !fetch.WindowStart.Valid {
		return golem.All[Record]()
	}
	return Records.EffectiveDate.GTE(fetch.WindowStart.Value)
}

// add accumulates the counters of other into r.
func (r *RecordIngest) add(other RecordIngest) {
	r.Inserted += other.Inserted
	r.Updated += other.Updated
	r.Retired += other.Retired
	r.Duplicates += other.Duplicates
}

// IngestRecords reconciles one account's stored records with a fetch. It is called by the
// system during a sync run and never by a user principal.
//
// The fetched lines are first identified (see banking.IdentifyRecords), which drops duplicates
// within the fetch and gives every line an identity key. They are then written in chunks of
// ingestChunkSize, each chunk in its own transaction retried on conflicts up to
// syncConflictRetries times: a line matching a stored row is left alone when unchanged, updated
// when changed (which also clears its gone mark) and inserted otherwise. Booked lines keyed only
// by fingerprint that match nothing are held back, provided every entry of the fetch was mapped,
// and placed afterwards by placeRewordableLines so that a bank rewording a line updates its row
// instead of adding a second one.
//
// When the fetch left pending entries unmapped (UnmappedPending > 0) it stops there, because
// the absence of a pending line proves nothing. Otherwise it marks stored pending rows inside
// the fetch window that the bank no longer returned as gone. It then hands over, from every gone
// pending line in the window that still holds corrections or tab memberships (not only those
// retired by this call), to the booked line that replaced it, when one is found.
//
// It returns the counts accumulated so far together with any error, so a failure part-way still
// reports the chunks already committed. Errors come from the store, from rows missing a
// selected column (errIncompleteRow) and from lines with an unrecognised direction
// (errUnknownDirection).
func IngestRecords(ctx context.Context, system System[Principal], userID, accountID golem.UUID, fetch RecordFetch) (RecordIngest, error) {
	identified := banking.IdentifyRecords(fetch.Records)
	ingest := RecordIngest{Duplicates: identified.Duplicates}
	returned := make(map[golem.UUID]struct{}, len(identified.Records))
	var unplaced []banking.IdentifiedRecord
	for chunk := range slices.Chunk(identified.Records, ingestChunkSize) {
		var written recordChunkResult
		err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
			var err error
			written, err = storeRecordChunk(ctx, tx, userID, accountID, chunk, maps.Clone(returned), fetch.Unmapped == 0)
			return err
		}, golem.RetryConflicts(syncConflictRetries))
		if err != nil {
			return ingest, err
		}
		ingest.add(written.ingest)
		for _, id := range written.returned {
			returned[id] = struct{}{}
		}
		unplaced = append(unplaced, written.unplaced...)
	}
	placed, err := placeRewordableLines(ctx, system, userID, accountID, unplaced, returned, fetch)
	ingest.add(placed)
	if err != nil {
		return ingest, err
	}
	if fetch.UnmappedPending > 0 {
		return ingest, nil
	}
	retired, err := retireVanishedPendingRecords(ctx, system, accountID, returned, fetch)
	ingest.Retired = retired
	if err != nil {
		return ingest, err
	}
	return ingest, handOverVanishedPendingLines(ctx, system, userID, accountID, fetch)
}

// recordChunkResult is the outcome of storing one chunk: the counters, the ids of the stored
// rows the chunk matched or wrote, and the booked fingerprint-keyed lines held back for
// placeRewordableLines.
type recordChunkResult struct {
	ingest   RecordIngest
	returned []golem.UUID
	unplaced []banking.IdentifiedRecord
}

// storeRecordChunk writes one chunk of identified lines inside tx. Each line is matched against
// the stored rows already loaded for the chunk, with claimed holding the rows matched by earlier
// chunks so a stored row serves at most one fetched line. An unmatched line is inserted, or held
// back as unplaced when rewordable is true and mayBeReworded accepts it; a matched line that
// differs is updated; an identical one is only claimed. It returns the counts, the ids to treat
// as returned by the bank and the held-back lines, or the first error.
func storeRecordChunk(ctx context.Context, tx *SystemTx[Principal], userID, accountID golem.UUID, chunk []banking.IdentifiedRecord, claimed map[golem.UUID]struct{}, rewordable bool) (recordChunkResult, error) {
	stored, err := storedRecordsMatching(ctx, tx, accountID, chunk, claimed)
	if err != nil {
		return recordChunkResult{}, err
	}
	var result recordChunkResult
	for _, record := range chunk {
		previous, found, err := stored.match(record)
		if err != nil {
			return recordChunkResult{}, err
		}
		current := previous
		switch {
		case !found && rewordable && mayBeReworded(record):
			result.unplaced = append(result.unplaced, record)
			continue
		case !found:
			if current, err = insertRecord(ctx, tx, userID, accountID, record); err != nil {
				return recordChunkResult{}, err
			}
			result.ingest.Inserted++
		case previous.unchangedBy(record):
		default:
			if current, err = updateRecord(ctx, tx, previous.id, record); err != nil {
				return recordChunkResult{}, err
			}
			result.ingest.Updated++
		}
		stored.claim(previous, current)
		result.returned = append(result.returned, current.id)
	}
	return result, nil
}

// knownRecord is the part of a stored record needed to match it against a fetched line: its
// id, the bank identifiers, identity key, raw payload, the amount, currency, direction and date
// facts, and whether it is currently marked gone.
type knownRecord struct {
	id             golem.UUID
	entryReference string
	transactionID  string
	identityKey    string
	raw            string
	facts          bankLineFacts
	gone           bool
}

// unchangedBy reports whether the stored record needs no write for record: it is not gone and
// has the same identity key and raw payload.
func (known knownRecord) unchangedBy(record banking.IdentifiedRecord) bool {
	return !known.gone && known.identityKey == record.IdentityKey && known.raw == record.Raw
}

// knownRecords indexes the stored records relevant to one chunk by entry reference,
// transaction id and identity key, and by fingerprint in counter order. claimed holds the ids
// already matched to a fetched line.
type knownRecords struct {
	byEntryReference map[string]knownRecord
	byTransactionID  map[string]knownRecord
	byIdentityKey    map[string]knownRecord
	byFingerprint    map[string][]knownRecord
	claimed          map[golem.UUID]struct{}
}

// match finds the stored record that record updates, trying in order the bank identifiers
// (matchByBankID), the identity key and, for a line not itself keyed by fingerprint, the
// unclaimed stored lines sharing its fingerprint in counter order. The bool reports whether one
// was found; the error comes from reading the line's amount and direction.
func (records knownRecords) match(record banking.IdentifiedRecord) (knownRecord, bool, error) {
	if known, found, err := records.matchByBankID(record); found || err != nil {
		return known, found, err
	}
	if known, found := records.unclaimed(records.byIdentityKey[record.IdentityKey]); found {
		return known, true, nil
	}
	if _, _, keyedByFingerprint := banking.FingerprintOfKey(record.IdentityKey); keyedByFingerprint {
		return knownRecord{}, false, nil
	}
	for _, known := range records.byFingerprint[record.Fingerprint] {
		if known, found := records.unclaimed(known); found {
			return known, true, nil
		}
	}
	return knownRecord{}, false, nil
}

// matchByBankID matches on the bank's own identifiers: the entry reference first, then the
// transaction id when the references do not conflict, then an identifier that moved between the
// two fields (matchByMovedID). Only unclaimed stored records match.
func (records knownRecords) matchByBankID(record banking.IdentifiedRecord) (knownRecord, bool, error) {
	if record.EntryReference != "" {
		if known, found := records.unclaimed(records.byEntryReference[record.EntryReference]); found {
			return known, true, nil
		}
	}
	if record.TransactionID != "" {
		if known, found := records.unclaimed(records.byTransactionID[record.TransactionID]); found && referencesAgree(known, record) {
			return known, true, nil
		}
	}
	return records.matchByMovedID(record)
}

// matchByMovedID matches a line carrying exactly one bank identifier to a stored line holding
// that same value in the other identifier field, when both are single-identifier lines with the
// same amount, currency, direction and date. This recognises a bank that moved its identifier
// between the entry reference and the transaction id.
func (records knownRecords) matchByMovedID(record banking.IdentifiedRecord) (knownRecord, bool, error) {
	facts, err := recordFactsOf(record)
	if err != nil {
		return knownRecord{}, false, err
	}
	line, single := singleIDLineOf(record.EntryReference, record.TransactionID, facts)
	if !single {
		return knownRecord{}, false, nil
	}
	otherField := records.byEntryReference
	if line.inEntry {
		otherField = records.byTransactionID
	}
	known, found := records.unclaimed(otherField[line.line.bankID])
	if !found {
		return knownRecord{}, false, nil
	}
	stored, single := singleIDLineOf(known.entryReference, known.transactionID, known.facts)
	return known, single && line.isSameLineWithItsIDMoved(stored), nil
}

// unclaimed returns known and true when it is a real record that no fetched line has claimed
// yet.
func (records knownRecords) unclaimed(known knownRecord) (knownRecord, bool) {
	if known == (knownRecord{}) {
		return knownRecord{}, false
	}
	_, taken := records.claimed[known.id]
	return known, !taken
}

// referencesAgree reports whether the stored and fetched entry references do not conflict:
// either is empty or they are equal.
func referencesAgree(known knownRecord, record banking.IdentifiedRecord) bool {
	return known.entryReference == "" || record.EntryReference == "" || known.entryReference == record.EntryReference
}

// claim records that current is now matched: it replaces the previous index entries with those
// of the written record and marks its id claimed. previous is the zero value for a new row.
func (records knownRecords) claim(previous, current knownRecord) {
	if previous != (knownRecord{}) {
		records.forget(previous)
	}
	records.remember(current)
	records.claimed[current.id] = struct{}{}
}

// forget removes known from the identifier and identity key indexes, but only the entries that
// still point at it.
func (records knownRecords) forget(known knownRecord) {
	forgetIn(records.byEntryReference, known.entryReference, known.id)
	forgetIn(records.byTransactionID, known.transactionID, known.id)
	forgetIn(records.byIdentityKey, known.identityKey, known.id)
}

// forgetIn deletes index[key] when it still refers to the record id.
func forgetIn(index map[string]knownRecord, key string, id golem.UUID) {
	if index[key].id == id {
		delete(index, key)
	}
}

// remember adds known to the identifier and identity key indexes; empty bank identifiers are
// not indexed.
func (records knownRecords) remember(known knownRecord) {
	if known.entryReference != "" {
		records.byEntryReference[known.entryReference] = known
	}
	if known.transactionID != "" {
		records.byTransactionID[known.transactionID] = known
	}
	records.byIdentityKey[known.identityKey] = known
}

// storedRecordsMatching loads the account's stored records, gone ones included, that could match
// any line of chunk (see ladderIdentifiersOf) and indexes them, with the fingerprint groups
// ordered by counter. claimed is shared with the returned index. It fails with errIncompleteRow
// on a row missing a selected column.
func storedRecordsMatching(ctx context.Context, tx *SystemTx[Principal], accountID golem.UUID, chunk []banking.IdentifiedRecord, claimed map[golem.UUID]struct{}) (knownRecords, error) {
	rows, err := tx.Records.FindMany(ctx,
		Records.Where(Records.AccountID.Eq(accountID).And(golem.Or(ladderIdentifiersOf(chunk)...))),
		Records.Select(Records.ID, Records.EntryReference, Records.TransactionID, Records.IdentityKey, Records.Raw, Records.GoneAt,
			Records.Amount, Records.Currency, Records.Direction, Records.EffectiveDate),
	)
	if err != nil {
		return knownRecords{}, err
	}
	known := knownRecords{
		byEntryReference: make(map[string]knownRecord, len(rows)),
		byTransactionID:  make(map[string]knownRecord, len(rows)),
		byIdentityKey:    make(map[string]knownRecord, len(rows)),
		byFingerprint:    make(map[string][]knownRecord),
		claimed:          claimed,
	}
	for _, row := range rows {
		record, err := knownRecordOf(row)
		if err != nil {
			return knownRecords{}, err
		}
		known.remember(record)
		if fingerprint, _, keyedByFingerprint := banking.FingerprintOfKey(record.identityKey); keyedByFingerprint {
			known.byFingerprint[fingerprint] = append(known.byFingerprint[fingerprint], record)
		}
	}
	for _, sameFingerprint := range known.byFingerprint {
		slices.SortFunc(sameFingerprint, byFingerprintCounter)
	}
	return known, nil
}

// byFingerprintCounter orders stored records by the counter of their fingerprint identity key.
func byFingerprintCounter(a, b knownRecord) int {
	_, first, _ := banking.FingerprintOfKey(a.identityKey)
	_, second, _ := banking.FingerprintOfKey(b.identityKey)
	return first - second
}

// ladderIdentifiersOf builds the alternatives of the stored-record lookup for a chunk: the
// chunk's identity keys, the fingerprint prefix of every line not keyed by fingerprint, and the
// chunk's entry references and transaction ids against both identifier columns.
func ladderIdentifiersOf(chunk []banking.IdentifiedRecord) []golem.Predicate[Record] {
	var bankIDs []string
	identifiers := make([]golem.Predicate[Record], 0, len(chunk)+3)
	identityKeys := make([]string, len(chunk))
	for i, record := range chunk {
		identityKeys[i] = record.IdentityKey
		if record.EntryReference != "" {
			bankIDs = append(bankIDs, record.EntryReference)
		}
		if record.TransactionID != "" {
			bankIDs = append(bankIDs, record.TransactionID)
		}
		if _, _, keyedByFingerprint := banking.FingerprintOfKey(record.IdentityKey); !keyedByFingerprint {
			identifiers = append(identifiers, Records.IdentityKey.Compare(golem.DefaultComparison()).StartsWith(banking.FingerprintKeyPrefix(record.Fingerprint)))
		}
	}
	identifiers = append(identifiers, Records.IdentityKey.Compare(golem.DefaultComparison()).In(identityKeys...))
	if len(bankIDs) > 0 {
		identifiers = append(identifiers,
			Records.EntryReference.Compare(golem.DefaultComparison()).In(bankIDs...),
			Records.TransactionID.Compare(golem.DefaultComparison()).In(bankIDs...),
		)
	}
	return identifiers
}

// knownRecordOf converts a stored row into a knownRecord. It fails with errIncompleteRow when a
// selected column is absent, or with the parse error of the amount.
func knownRecordOf(row golem.Row[Record]) (knownRecord, error) {
	id, hasID := golem.Value(row, Records.ID).Get()
	entryReference, hasEntryReference := golem.Value(row, Records.EntryReference).Get()
	transactionID, hasTransactionID := golem.Value(row, Records.TransactionID).Get()
	identityKey, hasIdentityKey := golem.Value(row, Records.IdentityKey).Get()
	raw, hasRaw := golem.Value(row, Records.Raw).Get()
	if !hasID || !hasEntryReference || !hasTransactionID || !hasIdentityKey || !hasRaw {
		return knownRecord{}, errIncompleteRow
	}
	goneAt, err := nullableValue(row, Records.GoneAt)
	if err != nil {
		return knownRecord{}, err
	}
	facts, err := rowFactsOf(row)
	if err != nil {
		return knownRecord{}, err
	}
	return knownRecord{
		id:             id,
		entryReference: entryReference,
		transactionID:  transactionID,
		identityKey:    identityKey,
		raw:            raw,
		facts:          facts,
		gone:           goneAt.Valid,
	}, nil
}

// rowFactsOf reads the amount, currency, direction and effective date of a stored row. It fails
// when a column is missing or the amount does not parse.
func rowFactsOf(row golem.Row[Record]) (bankLineFacts, error) {
	fields := rowFields[Record]{row: row}
	amount := required(&fields, Records.Amount)
	currency := required(&fields, Records.Currency)
	direction := required(&fields, Records.Direction)
	effectiveDate := required(&fields, Records.EffectiveDate)
	if fields.err != nil {
		return bankLineFacts{}, fields.err
	}
	return bankLineFactsOf(amount, currency, direction, effectiveDate)
}

// recordFactsOf reads the same facts from a fetched line. It fails with errUnknownDirection or
// when the amount does not parse.
func recordFactsOf(record banking.IdentifiedRecord) (bankLineFacts, error) {
	direction, err := directionOf(record.Direction)
	if err != nil {
		return bankLineFacts{}, err
	}
	return bankLineFactsOf(record.Amount, record.Currency, direction, record.EffectiveDate)
}

// knownRecordFrom describes the row with the given id as it is after writing record.
func knownRecordFrom(id golem.UUID, record banking.IdentifiedRecord) (knownRecord, error) {
	facts, err := recordFactsOf(record)
	return knownRecord{
		id:             id,
		entryReference: record.EntryReference,
		transactionID:  record.TransactionID,
		identityKey:    record.IdentityKey,
		raw:            record.Raw,
		facts:          facts,
	}, err
}

// insertRecord creates a record row for the user and account holding the bank columns of
// record, and returns it. It fails with errIncompleteRow when the created id is not returned.
func insertRecord(ctx context.Context, tx *SystemTx[Principal], userID, accountID golem.UUID, record banking.IdentifiedRecord) (knownRecord, error) {
	columns, err := bankColumnsOf(record)
	if err != nil {
		return knownRecord{}, err
	}
	values := append([]golem.CreateValue[Record]{Records.UserID.Create(userID), Records.AccountID.Create(accountID)}, columns.create...)
	row, err := tx.Records.Create(ctx, Records.Create(values...), Records.Select(Records.ID))
	if err != nil {
		return knownRecord{}, err
	}
	id, ok := golem.Value(row, Records.ID).Get()
	if !ok {
		return knownRecord{}, errIncompleteRow
	}
	return knownRecordFrom(id, record)
}

// updateRecord overwrites the bank columns of the stored record id with those of record and
// clears its gone mark. Columns owned by the user are untouched.
func updateRecord(ctx context.Context, tx *SystemTx[Principal], id golem.UUID, record banking.IdentifiedRecord) (knownRecord, error) {
	columns, err := bankColumnsOf(record)
	if err != nil {
		return knownRecord{}, err
	}
	if _, err := tx.Records.Update(ctx, Records.ByID.Value(id), Records.Update(Records.GoneAt.Null(), columns.update...)); err != nil {
		return knownRecord{}, err
	}
	return knownRecordFrom(id, record)
}

// modelColumns collects the same column values twice, as create values for an insert and as
// update values for an update, so one list drives both.
type modelColumns[M any] struct {
	create []golem.CreateValue[M]
	update []golem.UpdateValue[M]
}

// modelField is a required column that can be created and updated with a value.
type modelField[M, V any] interface {
	Create(V) golem.CreateValue[M]
	Set(V) golem.UpdateManyValue[M]
}

// optionalModelField is a nullable column, which can also be created and updated as null.
type optionalModelField[M, V any] interface {
	modelField[M, V]
	CreateNull() golem.CreateValue[M]
	Null() golem.UpdateManyValue[M]
}

// put appends a create value and its matching update value.
func (columns *modelColumns[M]) put(create golem.CreateValue[M], update golem.UpdateValue[M]) {
	columns.create = append(columns.create, create)
	columns.update = append(columns.update, update)
}

// putColumn adds value for a required column to both lists.
func putColumn[M, V any](columns *modelColumns[M], field modelField[M, V], value V) {
	columns.put(field.Create(value), field.Set(value))
}

// putOptionalColumn adds value for a nullable column to both lists, writing null when value is
// not valid.
func putOptionalColumn[M, V any](columns *modelColumns[M], field optionalModelField[M, V], value golem.Null[V]) {
	if value.Valid {
		columns.put(field.Create(value.Value), field.Set(value.Value))
		return
	}
	columns.put(field.CreateNull(), field.Null())
}

// bankColumnsOf returns the create and update values for every bank-owned column of record. It
// fails with errUnknownDirection for an unrecognised direction.
func bankColumnsOf(record banking.IdentifiedRecord) (modelColumns[Record], error) {
	direction, err := directionOf(record.Direction)
	if err != nil {
		return modelColumns[Record]{}, err
	}
	var columns modelColumns[Record]
	putColumn(&columns, Records.IdentityKey, record.IdentityKey)
	putColumn(&columns, Records.EntryReference, record.EntryReference)
	putColumn(&columns, Records.TransactionID, record.TransactionID)
	putColumn(&columns, Records.Status, recordStatusOf(record.Status))
	putOptionalColumn(&columns, Records.BookingDate, record.BookingDate)
	putOptionalColumn(&columns, Records.ValueDate, record.ValueDate)
	putOptionalColumn(&columns, Records.TransactionDate, record.TransactionDate)
	putColumn(&columns, Records.EffectiveDate, record.EffectiveDate)
	putColumn(&columns, Records.Amount, record.Amount)
	putColumn(&columns, Records.Currency, record.Currency)
	putColumn(&columns, Records.Direction, direction)
	putOptionalColumn(&columns, Records.BalanceAfter, record.BalanceAfter)
	putColumn(&columns, Records.BalanceAfterCurrency, record.BalanceAfterCurrency)
	putColumn(&columns, Records.CreditorName, record.CreditorName)
	putColumn(&columns, Records.DebtorName, record.DebtorName)
	putColumn(&columns, Records.CreditorIBAN, record.CreditorIBAN)
	putColumn(&columns, Records.DebtorIBAN, record.DebtorIBAN)
	putColumn(&columns, Records.CreditorAccountOther, record.CreditorAccountOther)
	putColumn(&columns, Records.DebtorAccountOther, record.DebtorAccountOther)
	putColumn(&columns, Records.CreditorAgentBIC, record.CreditorAgentBIC)
	putColumn(&columns, Records.CreditorAgentName, record.CreditorAgentName)
	putColumn(&columns, Records.DebtorAgentBIC, record.DebtorAgentBIC)
	putColumn(&columns, Records.DebtorAgentName, record.DebtorAgentName)
	putColumn(&columns, Records.BankCode, record.BankCode)
	putColumn(&columns, Records.BankSubCode, record.BankSubCode)
	putColumn(&columns, Records.BankCodeDescription, record.BankCodeDescription)
	putColumn(&columns, Records.MerchantCategoryCode, record.MerchantCategoryCode)
	putColumn(&columns, Records.ReferenceNumber, record.ReferenceNumber)
	putColumn(&columns, Records.ReferenceNumberSchema, record.ReferenceNumberSchema)
	putColumn(&columns, Records.RemittanceInformation, record.RemittanceInformation)
	putColumn(&columns, Records.ExchangeRate, record.ExchangeRate)
	putOptionalColumn(&columns, Records.InstructedAmount, record.InstructedAmount)
	putColumn(&columns, Records.InstructedCurrency, record.InstructedCurrency)
	putColumn(&columns, Records.Note, record.Note)
	putColumn(&columns, Records.Raw, record.Raw)
	return columns, nil
}

// recordStatusOf maps a banking status to a stored status; anything other than pending or
// cancelled is booked.
func recordStatusOf(status banking.RecordStatus) RecordStatus {
	switch status {
	case banking.RecordPending:
		return RecordPending
	case banking.RecordCancelled:
		return RecordCancelled
	default:
		return RecordBooked
	}
}

// retireVanishedPendingRecords marks as gone, at fetch.ObservedAt, the account's live pending
// records inside the fetch window whose ids are not in returned, and returns how many. It runs
// in one transaction retried on conflicts. It fails with errIncompleteRow or a store error.
func retireVanishedPendingRecords(ctx context.Context, system System[Principal], accountID golem.UUID, returned map[golem.UUID]struct{}, fetch RecordFetch) (int32, error) {
	var retired int32
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		rows, err := tx.Records.FindMany(ctx,
			Records.Where(golem.And(Records.AccountID.Eq(accountID), Records.Status.Eq(RecordPending), Records.GoneAt.IsNull(), fetch.covers())),
			Records.Select(Records.ID),
		)
		if err != nil {
			return err
		}
		var vanished []golem.UUID
		for _, row := range rows {
			id, ok := golem.Value(row, Records.ID).Get()
			if !ok {
				return errIncompleteRow
			}
			if _, stillReturned := returned[id]; !stillReturned {
				vanished = append(vanished, id)
			}
		}
		retired = 0
		if len(vanished) == 0 {
			return nil
		}
		count, err := tx.Records.UpdateMany(ctx, Records.ID.In(vanished...), Records.UpdateMany(Records.GoneAt.Set(fetch.ObservedAt)))
		retired = int32(count)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	return retired, err
}

// directionOf maps a banking direction to a stored direction, failing with errUnknownDirection
// for any other value.
func directionOf(direction banking.Direction) (Direction, error) {
	switch direction {
	case banking.DirectionCredit:
		return DirectionCredit, nil
	case banking.DirectionDebit:
		return DirectionDebit, nil
	default:
		return "", fmt.Errorf("%w: %q", errUnknownDirection, direction)
	}
}

package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

type storedRecord struct {
	id             golem.UUID
	entryReference string
	transactionID  string
	identityKey    string
	status         store.RecordStatus
	remittance     string
	goneAt         golem.Null[time.Time]
	updatedAt      time.Time
}

func bankLine(entryReference, transactionID, status, remittance string) enablebanking.TransactionEntry {
	return enablebanking.TransactionEntry{
		EntryReference:       entryReference,
		TransactionID:        transactionID,
		Status:               status,
		BookingDate:          "2026-12-01",
		TransactionAmount:    enablebanking.Amount{Amount: "4.20", Currency: "EUR"},
		CreditDebitIndicator: "DBIT",
		Creditor:             &enablebanking.Party{Name: "Coffee"},
		RemittanceInfo:       enablebanking.FlexString(remittance),
	}
}

func fetchedRecords(t *testing.T, lines ...enablebanking.TransactionEntry) []banking.MappedRecord {
	t.Helper()
	records := make([]banking.MappedRecord, len(lines))
	for i, line := range lines {
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatalf("encode bank line: %v", err)
		}
		var fetched enablebanking.TransactionEntry
		if err := json.Unmarshal(encoded, &fetched); err != nil {
			t.Fatalf("decode bank line: %v", err)
		}
		if records[i], err = banking.MapRecord(fetched); err != nil {
			t.Fatalf("map bank line: %v", err)
		}
	}
	return records
}

func ingestRecords(t *testing.T, fixture syncFixture, records []banking.MappedRecord) store.RecordIngest {
	t.Helper()
	return ingestFetch(t, fixture, store.RecordFetch{Records: records, ObservedAt: fixture.env.Clock.Now()})
}

func ingestFetch(t *testing.T, fixture syncFixture, fetch store.RecordFetch) store.RecordIngest {
	t.Helper()
	result, err := store.IngestRecords(context.Background(), fixture.env.System, fixture.user.ID, fixture.accounts[0].id, fetch)
	if err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	return result
}

func storedRecords(t *testing.T, fixture syncFixture, account syncAccount) []storedRecord {
	t.Helper()
	rows, err := fixture.env.System.Records.FindMany(context.Background(),
		store.Records.Where(store.Records.AccountID.Eq(account.id)),
		store.Records.OrderBy(store.Records.CreatedAt.Asc(), store.Records.IdentityKey.Asc()),
		store.Records.Select(store.Records.ID, store.Records.EntryReference, store.Records.TransactionID, store.Records.IdentityKey,
			store.Records.Status, store.Records.RemittanceInformation, store.Records.GoneAt, store.Records.UpdatedAt))
	if err != nil {
		t.Fatalf("read records: %v", err)
	}
	records := make([]storedRecord, len(rows))
	for i, row := range rows {
		records[i].id, _ = golem.Value(row, store.Records.ID).Get()
		records[i].entryReference, _ = golem.Value(row, store.Records.EntryReference).Get()
		records[i].transactionID, _ = golem.Value(row, store.Records.TransactionID).Get()
		records[i].identityKey, _ = golem.Value(row, store.Records.IdentityKey).Get()
		records[i].status, _ = golem.Value(row, store.Records.Status).Get()
		records[i].remittance, _ = golem.Value(row, store.Records.RemittanceInformation).Get()
		records[i].goneAt.Value, records[i].goneAt.Valid = golem.Value(row, store.Records.GoneAt).Get()
		records[i].updatedAt, _ = golem.Value(row, store.Records.UpdatedAt).Get()
	}
	return records
}

func recordWithKey(t *testing.T, records []storedRecord, identityKey string) storedRecord {
	t.Helper()
	for _, record := range records {
		if record.identityKey == identityKey {
			return record
		}
	}
	t.Fatalf("no record with identity %s among %+v", identityKey, records)
	return storedRecord{}
}

func TestIngestRecordsWritesNothingOnAResyncOfTheSameWindow(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	window := fetchedRecords(t,
		bankLine("ER-1", "TX-1", "BOOK", "CARTE COFFEE"),
		bankLine("", "TX-2", "PDNG", "CARTE COFFEE"),
		bankLine("", "", "BOOK", "CARTE COFFEE"),
		bankLine("", "", "BOOK", "CARTE COFFEE"),
	)

	first := ingestRecords(t, fixture, window)
	before := storedRecords(t, fixture, fixture.accounts[0])
	env.Clock.Advance(time.Hour)
	again := ingestRecords(t, fixture, window)
	after := storedRecords(t, fixture, fixture.accounts[0])

	if first != (store.RecordIngest{Inserted: 4}) {
		t.Fatalf("first ingest = %+v, want 4 inserted", first)
	}
	if again != (store.RecordIngest{}) {
		t.Fatalf("resync = %+v, want nothing written", again)
	}
	if len(after) != 4 {
		t.Fatalf("account stores %d records, want 4", len(after))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("record %s changed on a resync: %+v became %+v", before[i].identityKey, before[i], after[i])
		}
	}
	recordWithKey(t, after, "ref:ER-1")
	recordWithKey(t, after, "txn:TX-2")
}

func TestIngestRecordsUpdatesTheRowWhenTheBanksVersionChanges(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "TX-1", "BOOK", "CARTE COFFEE")))
	before := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-1")
	env.Clock.Advance(time.Hour)

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "TX-9", "BOOK", "CARTE COFFEE SHOP PARIS")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	after := recordWithKey(t, records, "ref:ER-1")
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 {
		t.Fatalf("ingest = %+v with %d records, want one updated row", result, len(records))
	}
	if after.id != before.id || after.remittance != "CARTE COFFEE SHOP PARIS" || after.transactionID != "TX-9" {
		t.Fatalf("updated record = %+v, want the same row with the bank's new version", after)
	}
	if !after.updatedAt.After(before.updatedAt) {
		t.Fatalf("updated_at stayed %s, want it moved past %s", after.updatedAt, before.updatedAt)
	}
}

func TestIngestRecordsUpgradesATransactionIDRowWhenTheBankAddsAnEntryReference(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "TX-1", "BOOK", "CARTE COFFEE")))
	before := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "txn:TX-1")

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "TX-1", "BOOK", "CARTE COFFEE")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 {
		t.Fatalf("ingest = %+v with %d records, want the one row updated", result, len(records))
	}
	if after := records[0]; after.id != before.id || after.identityKey != "ref:ER-1" || after.entryReference != "ER-1" {
		t.Fatalf("record = %+v, want row %s keyed ref:ER-1", after, before.id)
	}
}

func TestIngestRecordsKeepsThePendingRowWhenItIsBookedUnderTheSameIdentity(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "", "PDNG", "CARTE COFFEE")))
	pending := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-1")

	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "", "BOOK", "CARTE COFFEE")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if len(records) != 1 || records[0].id != pending.id || records[0].status != store.RecordBooked || records[0].goneAt.Valid {
		t.Fatalf("records = %+v, want pending row %s booked in place", records, pending.id)
	}
	if pending.status != store.RecordPending {
		t.Fatalf("first version stored as %s, want pending", pending.status)
	}
}

func TestIngestRecordsMarksAPendingLineTheBankStoppedReturningAsGoneAndKeepsIt(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	booked := bankLine("ER-B", "", "BOOK", "CARTE COFFEE")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE TEA"), booked))
	env.Clock.Advance(time.Hour)
	retiredAt := env.Clock.Now()

	vanished := ingestRecords(t, fixture, fetchedRecords(t, booked))
	quiet := ingestRecords(t, fixture, fetchedRecords(t, booked))
	empty := ingestRecords(t, fixture, nil)

	records := storedRecords(t, fixture, fixture.accounts[0])
	gone, live := recordWithKey(t, records, "ref:ER-P"), recordWithKey(t, records, "ref:ER-B")
	if vanished != (store.RecordIngest{Retired: 1}) || quiet != (store.RecordIngest{}) || empty != (store.RecordIngest{}) {
		t.Fatalf("ingests = %+v, %+v, %+v, want the pending line retired once", vanished, quiet, empty)
	}
	if len(records) != 2 || !gone.goneAt.Valid || !gone.goneAt.Value.Equal(retiredAt) || gone.status != store.RecordPending {
		t.Fatalf("records = %+v, want the vanished pending line kept and gone at %s", records, retiredAt)
	}
	if live.goneAt.Valid {
		t.Fatalf("booked line %+v was marked gone although booked lines outside the window are never touched", live)
	}
}

func TestIngestRecordsBringsBackAGoneLineTheBankReturnsAgain(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	pending := fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE TEA"))
	ingestRecords(t, fixture, pending)
	ingestRecords(t, fixture, nil)

	result := ingestRecords(t, fixture, pending)

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 || records[0].goneAt.Valid {
		t.Fatalf("ingest = %+v, records = %+v, want the returned line live again", result, records)
	}
}

func TestManualSyncStoresEveryBankLineAsARecordIncludingLinkedCardCopies(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "current")
	card := fixture.addTypedAccount(t, "card", "EUR", "CARD")
	fixture.accounts = append(fixture.accounts, card)
	currentPayment := syncEntry("current-payment", "10.68", "DBIT", "Tfl Contactless C")
	currentPayment.RemittanceInfo = "CARTE 01/12/26 TFL CONTACTLESS C CB*9012"
	cardPayment := syncEntry("card-payment", "10.68", "DBIT", "Tfl Contactless Charge")
	cardPayment.RemittanceInfo = "CARTE 01/12/26 TFL CONTACTLESS CHARGE | 8,90 GBP"
	repeated := syncEntry("current-payment", "10.68", "DBIT", "Tfl Contactless C")
	repeated.RemittanceInfo = currentPayment.RemittanceInfo
	fixture.bankHoldsFor(fixture.accounts[0], []enablebanking.TransactionEntry{currentPayment, repeated}, syncBalance("closingBooked", "100.00", "EUR"))
	fixture.bankHoldsFor(card, []enablebanking.TransactionEntry{cardPayment}, syncBalance("closingBooked", "100.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded {
		t.Fatalf("run ended %s with code %q", done.status, done.errorCode)
	}
	current := storedRecords(t, fixture, fixture.accounts[0])
	if len(current) != 1 || current[0].identityKey != "txn:current-payment" {
		t.Fatalf("current account records = %+v, want its own copy of the payment", current)
	}
	if cardRecords := storedRecords(t, fixture, card); len(cardRecords) != 1 || cardRecords[0].identityKey != "txn:card-payment" {
		t.Fatalf("card records = %+v, want the card copy", cardRecords)
	}
}

func TestIngestRecordsNeverRetiresACancelledLine(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-C", "", "CNCL", "CARTE TEA")))

	result := ingestRecords(t, fixture, nil)

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{}) || len(records) != 1 || records[0].status != store.RecordCancelled || records[0].goneAt.Valid {
		t.Fatalf("ingest = %+v, records = %+v, want the cancelled line kept live", result, records)
	}
}

func TestIngestRecordsRetiresNothingWhenALineOfTheFetchCouldNotBeMapped(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE TEA")))

	result := ingestFetch(t, fixture, store.RecordFetch{Unmapped: 1, ObservedAt: env.Clock.Now()})

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{}) || records[0].goneAt.Valid {
		t.Fatalf("ingest = %+v, records = %+v, want the pending line kept live", result, records)
	}
}

func TestIngestRecordsStoresOneRowWhenTheFetchCarriesTheSameIDTwice(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	booked, pending := bankLine("ER-1", "", "BOOK", "CARTE COFFEE"), bankLine("ER-1", "", "PDNG", "CARTE COFFEE PENDING")

	first := ingestRecords(t, fixture, fetchedRecords(t, booked, pending))
	again := ingestRecords(t, fixture, fetchedRecords(t, pending, booked))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if first != (store.RecordIngest{Inserted: 1, Duplicates: 1}) || again != (store.RecordIngest{Duplicates: 1}) {
		t.Fatalf("ingests = %+v then %+v, want one insert then nothing, one duplicate each", first, again)
	}
	if len(records) != 1 || records[0].status != store.RecordBooked || records[0].remittance != "CARTE COFFEE" {
		t.Fatalf("records = %+v, want the booked version only", records)
	}
}

func TestIngestRecordsUpgradesAFingerprintRowWhenTheBankStartsSendingAnID(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE"), bankLine("", "", "BOOK", "CARTE TEA")))
	before := storedRecords(t, fixture, fixture.accounts[0])

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-1", "", "BOOK", "CARTE COFFEE"), bankLine("", "", "BOOK", "CARTE TEA")))

	after := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(after) != 2 {
		t.Fatalf("ingest = %+v with %d records, want the coffee row upgraded in place", result, len(after))
	}
	upgraded := recordWithKey(t, after, "ref:ER-1")
	if upgraded.id != before[0].id && upgraded.id != before[1].id {
		t.Fatalf("upgraded record %+v is a new row, want one of %+v", upgraded, before)
	}
	if upgraded.remittance != "CARTE COFFEE" {
		t.Fatalf("the ref line took over %+v, want the coffee row", upgraded)
	}
}

func TestManualSyncCountsALineThatCannotBecomeARecordAsSkipped(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	unreadableBalance := syncEntry("t-balance", "3.00", "DBIT", "Shop")
	unreadableBalance.BalanceAfterTransaction = &enablebanking.Amount{Amount: "not a number", Currency: "EUR"}
	fixture.bankHolds([]enablebanking.TransactionEntry{syncEntry("t-ok", "2.00", "DBIT", "Shop"), unreadableBalance}, syncBalance("closingBooked", "100.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncPartial || done.errorCode != "entries_skipped" || done.ingested != 1 || done.skipped != 1 {
		t.Fatalf("run ended %s/%q with ingested=%d skipped=%d, want partial/entries_skipped 1/1", done.status, done.errorCode, done.ingested, done.skipped)
	}
	if records := storedRecords(t, fixture, fixture.accounts[0]); len(records) != 1 || records[0].identityKey != "txn:t-ok" {
		t.Fatalf("records = %+v, want only the readable line", records)
	}
}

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

func TestIngestRecordsKeepsOneRowWhenTheBankMovesItsIDIntoTheEntryReference(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE")))
	before := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "txn:BANK-1")

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 {
		t.Fatalf("ingest = %+v with %d records, want the one row updated", result, len(records))
	}
	if after := records[0]; after.id != before.id || after.identityKey != "ref:BANK-1" || after.entryReference != "BANK-1" {
		t.Fatalf("record = %+v, want row %s keyed ref:BANK-1", after, before.id)
	}
}

func TestIngestRecordsKeepsOneRowWhenTheBankMovesItsIDIntoTheTransactionID(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")))
	before := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:BANK-1")

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 || records[0].id != before.id {
		t.Fatalf("ingest = %+v with records %+v, want row %s updated in place", result, records, before.id)
	}
}

func TestIngestRecordsKeepsTwoRowsWhenAnIDAppearsInTheOtherFieldOfARowThatHasItsOwn(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-OWN", "BANK-1", "BOOK", "CARTE COFFEE")))

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-OWN", "BANK-1", "BOOK", "CARTE COFFEE"), bankLine("BANK-1", "", "BOOK", "CARTE TEA")))

	if records := storedRecords(t, fixture, fixture.accounts[0]); result.Inserted != 1 || len(records) != 2 {
		t.Fatalf("ingest = %+v with %d records, want the second line stored separately", result, len(records))
	}
}

func TestIngestRecordsKeepsTwoRowsWhenAMovedIDCarriesAnotherDate(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE")))
	other := bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")
	other.BookingDate = "2026-12-02"

	result := ingestRecords(t, fixture, fetchedRecords(t, other))

	if records := storedRecords(t, fixture, fixture.accounts[0]); result != (store.RecordIngest{Inserted: 1}) || len(records) != 2 {
		t.Fatalf("ingest = %+v, records = %+v, want two separate bank lines", result, records)
	}
}

func TestIngestRecordsKeepsTwoRowsWhenAMovedIDCarriesAnotherAmount(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE")))
	other := bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")
	other.TransactionAmount.Amount = "9.99"

	result := ingestRecords(t, fixture, fetchedRecords(t, other))

	if records := storedRecords(t, fixture, fixture.accounts[0]); result != (store.RecordIngest{Inserted: 1}) || len(records) != 2 {
		t.Fatalf("ingest = %+v, records = %+v, want two separate bank lines", result, records)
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

func TestIngestRecordsRetiresNothingWhenAPendingLineOfTheFetchCouldNotBeMapped(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE TEA")))

	result := ingestFetch(t, fixture, store.RecordFetch{UnmappedPending: 1, ObservedAt: env.Clock.Now()})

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

func TestRegroupEveryUserMergesALineStoredTwiceBecauseItsBankIDMovedAndKeepsWhatWasAttached(t *testing.T) {
	ctx := context.Background()
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE"), bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")))
	stored := storedRecords(t, fixture, fixture.accounts[0])
	kept, repeated := recordWithKey(t, stored, "txn:BANK-1"), recordWithKey(t, stored, "ref:BANK-1")
	category, err := env.System.Categories.Create(ctx, store.Categories.Create(store.Categories.UserID.Create(fixture.user.ID), store.Categories.Name.Create("Coffee"),
		store.Categories.Color.Create(store.ColorAmber)), store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create a category: %v", err)
	}
	categoryID, _ := golem.Value(category, store.Categories.ID).Get()
	if _, err := env.System.Corrections.Create(ctx, store.Corrections.Create(store.Corrections.UserID.Create(fixture.user.ID), store.Corrections.RecordID.Create(kept.id),
		store.Corrections.Kind.Create(store.CorrectionCategory), store.Corrections.CategoryID.Create(categoryID))); err != nil {
		t.Fatalf("set the category by hand: %v", err)
	}
	tab, err := env.System.Tabs.Create(ctx, store.Tabs.Create(store.Tabs.UserID.Create(fixture.user.ID), store.Tabs.Name.Create("Trip")), store.Tabs.Select(store.Tabs.ID))
	if err != nil {
		t.Fatalf("create a tab: %v", err)
	}
	tabID, _ := golem.Value(tab, store.Tabs.ID).Get()
	if _, err := env.System.TabMembers.Create(ctx, store.TabMembers.Create(store.TabMembers.UserID.Create(fixture.user.ID), store.TabMembers.TabID.Create(tabID), store.TabMembers.RecordID.Create(repeated.id))); err != nil {
		t.Fatalf("add the repeated line to the tab: %v", err)
	}

	if _, _, err := store.RegroupEveryUser(ctx, env.System); err != nil {
		t.Fatalf("regroup: %v", err)
	}

	if records := storedRecords(t, fixture, fixture.accounts[0]); len(records) != 1 || records[0].id != kept.id {
		t.Fatalf("records = %+v, want only the first stored line %s", records, kept.id)
	}
	corrections, err := env.System.Corrections.FindMany(ctx, store.Corrections.Where(store.Corrections.UserID.Eq(fixture.user.ID)), store.Corrections.Select(store.Corrections.RecordID, store.Corrections.CategoryID))
	if err != nil || len(corrections) != 1 {
		t.Fatalf("corrections = %d (%v), want the hand-set category kept", len(corrections), err)
	}
	if recordID, _ := golem.Value(corrections[0], store.Corrections.RecordID).Get(); recordID != kept.id {
		t.Fatalf("category correction on %s, want %s", recordID, kept.id)
	}
	members, err := env.System.TabMembers.FindMany(ctx, store.TabMembers.Where(store.TabMembers.TabID.Eq(tabID)), store.TabMembers.Select(store.TabMembers.RecordID))
	if err != nil || len(members) != 1 {
		t.Fatalf("tab members = %d (%v), want the line still in the tab", len(members), err)
	}
	if recordID, _ := golem.Value(members[0], store.TabMembers.RecordID).Get(); recordID != kept.id {
		t.Fatalf("tab holds %s, want %s", recordID, kept.id)
	}

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")))
	if records := storedRecords(t, fixture, fixture.accounts[0]); result.Inserted != 0 || len(records) != 1 || records[0].identityKey != "ref:BANK-1" {
		t.Fatalf("after the next sync: ingest %+v, records %+v, want the kept line rekeyed in place", result, records)
	}
}

func TestIngestRecordsPrefersAnExactTransactionIDOverAnIDMovedFromTheOtherField(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-X", "BOOK", "CARTE COFFEE"), bankLine("", "BANK-Y", "BOOK", "CARTE TEA")))
	stored := storedRecords(t, fixture, fixture.accounts[0])
	untouched, exact := recordWithKey(t, stored, "txn:BANK-X"), recordWithKey(t, stored, "txn:BANK-Y")

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("BANK-X", "BANK-Y", "BOOK", "CARTE TEA")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 2 {
		t.Fatalf("ingest = %+v with %d records, want one row updated", result, len(records))
	}
	if updated := recordWithKey(t, records, "ref:BANK-X"); updated.id != exact.id {
		t.Fatalf("the line updated %s, want the exact transaction ID match %s", updated.id, exact.id)
	}
	if still := recordWithKey(t, records, "txn:BANK-X"); still.id != untouched.id {
		t.Fatalf("row %s changed, want it left alone", untouched.id)
	}
}

func storedTwice(t *testing.T, fixture syncFixture, repeated enablebanking.TransactionEntry) (kept, again storedRecord) {
	t.Helper()
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE"), repeated))
	stored := storedRecords(t, fixture, fixture.accounts[0])
	return recordWithKey(t, stored, "txn:BANK-1"), recordWithKey(t, stored, "ref:BANK-1")
}

func newCategory(t *testing.T, fixture syncFixture, name string) golem.UUID {
	t.Helper()
	row, err := fixture.env.System.Categories.Create(context.Background(), store.Categories.Create(store.Categories.UserID.Create(fixture.user.ID), store.Categories.Name.Create(name),
		store.Categories.Color.Create(store.ColorAmber)), store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create category %s: %v", name, err)
	}
	id, _ := golem.Value(row, store.Categories.ID).Get()
	return id
}

func setCategory(t *testing.T, fixture syncFixture, recordID, categoryID golem.UUID) {
	t.Helper()
	if _, err := fixture.env.System.Corrections.Create(context.Background(), store.Corrections.Create(store.Corrections.UserID.Create(fixture.user.ID), store.Corrections.RecordID.Create(recordID),
		store.Corrections.Kind.Create(store.CorrectionCategory), store.Corrections.CategoryID.Create(categoryID))); err != nil {
		t.Fatalf("set category: %v", err)
	}
}

func categoryCorrections(t *testing.T, fixture syncFixture) map[golem.UUID]golem.UUID {
	t.Helper()
	rows, err := fixture.env.System.Corrections.FindMany(context.Background(), store.Corrections.Where(store.Corrections.UserID.Eq(fixture.user.ID)),
		store.Corrections.Select(store.Corrections.RecordID, store.Corrections.CategoryID))
	if err != nil {
		t.Fatalf("read corrections: %v", err)
	}
	byRecord := map[golem.UUID]golem.UUID{}
	for _, row := range rows {
		recordID, _ := golem.Value(row, store.Corrections.RecordID).Get()
		category, _ := golem.Value(row, store.Corrections.CategoryID).Get()
		if _, twice := byRecord[recordID]; twice {
			t.Fatalf("record %s has two category corrections", recordID)
		}
		byRecord[recordID] = category
	}
	return byRecord
}

func regroupEveryUser(t *testing.T, fixture syncFixture) store.LedgerRegroup {
	t.Helper()
	_, result, err := store.RegroupEveryUser(context.Background(), fixture.env.System)
	if err != nil {
		t.Fatalf("regroup: %v", err)
	}
	return result
}

func TestMergingALineStoredTwiceMovesTheRepeatedLinesCategoryAndRunsOnce(t *testing.T) {
	fixture := newSyncFixture(t, newSyncEnv(t), "alice", "acc-1")
	kept, again := storedTwice(t, fixture, bankLine("BANK-1", "", "BOOK", "CARTE COFFEE"))
	coffee := newCategory(t, fixture, "Coffee")
	setCategory(t, fixture, again.id, coffee)

	first, second := regroupEveryUser(t, fixture), regroupEveryUser(t, fixture)

	if first.Merged != 1 || second.Merged != 0 {
		t.Fatalf("merged %d then %d, want 1 then 0", first.Merged, second.Merged)
	}
	if categories := categoryCorrections(t, fixture); len(categories) != 1 || categories[kept.id] != coffee {
		t.Fatalf("categories = %v, want %s on the kept line %s", categories, coffee, kept.id)
	}
}

func TestMergingALineStoredTwiceKeepsTheKeptLinesOwnCategory(t *testing.T) {
	fixture := newSyncFixture(t, newSyncEnv(t), "alice", "acc-1")
	kept, again := storedTwice(t, fixture, bankLine("BANK-1", "", "BOOK", "CARTE COFFEE"))
	coffee, tea := newCategory(t, fixture, "Coffee"), newCategory(t, fixture, "Tea")
	setCategory(t, fixture, kept.id, coffee)
	setCategory(t, fixture, again.id, tea)

	regroupEveryUser(t, fixture)

	if categories := categoryCorrections(t, fixture); len(categories) != 1 || categories[kept.id] != coffee {
		t.Fatalf("categories = %v, want only %s on the kept line", categories, coffee)
	}
}

func TestLinesSharingABankIDButNotTheirAmountAreNotMerged(t *testing.T) {
	fixture := newSyncFixture(t, newSyncEnv(t), "alice", "acc-1")
	different := bankLine("BANK-1", "", "BOOK", "CARTE COFFEE")
	different.TransactionAmount.Amount = "9.99"
	storedTwice(t, fixture, different)

	if result := regroupEveryUser(t, fixture); result.Merged != 0 || len(storedRecords(t, fixture, fixture.accounts[0])) != 2 {
		t.Fatalf("merged %d, want both lines kept", result.Merged)
	}
}

func TestMergingALineStoredTwiceMovesItsLinkToAnotherLine(t *testing.T) {
	ctx := context.Background()
	fixture := newSyncFixture(t, newSyncEnv(t), "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "BANK-1", "BOOK", "CARTE COFFEE"), bankLine("BANK-1", "", "BOOK", "CARTE COFFEE"), bankLine("OTHER", "", "BOOK", "CARTE TEA")))
	stored := storedRecords(t, fixture, fixture.accounts[0])
	kept, again, other := recordWithKey(t, stored, "txn:BANK-1"), recordWithKey(t, stored, "ref:BANK-1"), recordWithKey(t, stored, "ref:OTHER")
	if _, err := fixture.env.System.Corrections.Create(ctx, store.Corrections.Create(store.Corrections.UserID.Create(fixture.user.ID), store.Corrections.RecordID.Create(other.id),
		store.Corrections.Kind.Create(store.CorrectionTogether), store.Corrections.OtherRecordID.Create(again.id))); err != nil {
		t.Fatalf("link the lines: %v", err)
	}

	regroupEveryUser(t, fixture)

	rows, err := fixture.env.System.Corrections.FindMany(ctx, store.Corrections.Where(store.Corrections.UserID.Eq(fixture.user.ID)),
		store.Corrections.Select(store.Corrections.RecordID, store.Corrections.OtherRecordID))
	if err != nil || len(rows) != 1 {
		t.Fatalf("corrections = %d (%v), want the one link kept", len(rows), err)
	}
	recordID, _ := golem.Value(rows[0], store.Corrections.RecordID).Get()
	linked, _ := golem.Value(rows[0], store.Corrections.OtherRecordID).Get()
	if recordID != other.id || linked != kept.id {
		t.Fatalf("link %s -> %v, want %s -> %s", recordID, linked, other.id, kept.id)
	}
}

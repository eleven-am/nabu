package store_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type eventView struct {
	id          golem.UUID
	kind        store.EventKind
	moveKind    store.MoveKind
	groupedBy   store.GroupReason
	doubt       store.EventDoubt
	status      store.RecordStatus
	face        golem.UUID
	amount      string
	direction   store.Direction
	payeeKey    string
	category    golem.Null[golem.UUID]
	reason      store.CategoryReason
	refundOf    golem.Null[golem.UUID]
	description string
	records     []golem.UUID
}

func (view eventView) withoutIdentity(faces map[golem.UUID]golem.UUID) eventView {
	view.id = golem.UUID{}
	if view.refundOf.Valid {
		view.refundOf.Value = faces[view.refundOf.Value]
	}
	return view
}

type ledgerFixture struct {
	syncFixture
	current syncAccount
	card    syncAccount
	savings syncAccount
}

func newLedgerFixture(t *testing.T, username string) ledgerFixture {
	t.Helper()
	return ledgerFixtureIn(t, newSyncEnv(t), username)
}

func ledgerFixtureIn(t *testing.T, env *storetest.Env, username string) ledgerFixture {
	t.Helper()
	fixture := newSyncFixture(t, env, username)
	return ledgerFixture{
		syncFixture: fixture,
		current:     fixture.addTypedAccount(t, "current", "EUR", "CACC"),
		card:        fixture.addTypedAccount(t, "card", "EUR", "CARD"),
		savings:     fixture.addTypedAccount(t, "savings", "EUR", "SVGS"),
	}
}

func ledgerLine(entryReference, day, amount, indicator, party, remittance string) enablebanking.TransactionEntry {
	line := enablebanking.TransactionEntry{
		EntryReference:       entryReference,
		Status:               "BOOK",
		BookingDate:          day,
		TransactionAmount:    enablebanking.Amount{Amount: amount, Currency: "EUR"},
		CreditDebitIndicator: indicator,
		RemittanceInfo:       enablebanking.FlexString(remittance),
	}
	if indicator == "CRDT" {
		line.Debtor = &enablebanking.Party{Name: party}
	} else {
		line.Creditor = &enablebanking.Party{Name: party}
	}
	return line
}

func (f ledgerFixture) bankSends(t *testing.T, account syncAccount, lines ...enablebanking.TransactionEntry) {
	t.Helper()
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: f.env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), f.env.System, f.user.ID, account.id, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
}

func (f ledgerFixture) regroup(t *testing.T) store.LedgerRegroup {
	t.Helper()
	result, err := store.RegroupLedger(context.Background(), f.env.System, f.user.ID)
	if err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}
	return result
}

func (f ledgerFixture) recordID(t *testing.T, account syncAccount, entryReference string) golem.UUID {
	t.Helper()
	return recordWithKey(t, storedRecords(t, f.syncFixture, account), "ref:"+entryReference).id
}

func (f ledgerFixture) events(t *testing.T) []eventView {
	t.Helper()
	ctx := context.Background()
	rows, err := f.env.System.Events.FindMany(ctx,
		store.Events.Where(store.Events.UserID.Eq(f.user.ID)),
		store.Events.OrderBy(store.Events.Date.Asc(), store.Events.FaceRecordID.Asc()),
		store.Events.Select(store.Events.ID, store.Events.Kind, store.Events.MoveKind, store.Events.GroupedBy, store.Events.Doubt, store.Events.Status,
			store.Events.FaceRecordID, store.Events.Amount, store.Events.Direction, store.Events.PayeeKey, store.Events.CategoryID,
			store.Events.CategoryReason, store.Events.RefundOfEventID, store.Events.Description))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	members := f.eventMembers(t)
	views := make([]eventView, len(rows))
	for i, row := range rows {
		view := &views[i]
		view.id, _ = golem.Value(row, store.Events.ID).Get()
		view.kind, _ = golem.Value(row, store.Events.Kind).Get()
		view.moveKind, _ = golem.Value(row, store.Events.MoveKind).Get()
		view.groupedBy, _ = golem.Value(row, store.Events.GroupedBy).Get()
		view.doubt, _ = golem.Value(row, store.Events.Doubt).Get()
		view.status, _ = golem.Value(row, store.Events.Status).Get()
		view.face, _ = golem.Value(row, store.Events.FaceRecordID).Get()
		amount, _ := golem.Value(row, store.Events.Amount).Get()
		view.amount = amount.String()
		view.direction, _ = golem.Value(row, store.Events.Direction).Get()
		view.payeeKey, _ = golem.Value(row, store.Events.PayeeKey).Get()
		view.category.Value, view.category.Valid = golem.Value(row, store.Events.CategoryID).Get()
		view.reason, _ = golem.Value(row, store.Events.CategoryReason).Get()
		view.refundOf.Value, view.refundOf.Valid = golem.Value(row, store.Events.RefundOfEventID).Get()
		view.description, _ = golem.Value(row, store.Events.Description).Get()
		view.records = members[view.id]
	}
	return views
}

func (f ledgerFixture) eventMembers(t *testing.T) map[golem.UUID][]golem.UUID {
	t.Helper()
	rows, err := f.env.System.Records.FindMany(context.Background(),
		store.Records.Where(store.Records.UserID.Eq(f.user.ID)),
		store.Records.Select(store.Records.ID, store.Records.EventID))
	if err != nil {
		t.Fatalf("read record links: %v", err)
	}
	members := map[golem.UUID][]golem.UUID{}
	for _, row := range rows {
		id, _ := golem.Value(row, store.Records.ID).Get()
		if eventID, linked := golem.Value(row, store.Records.EventID).Get(); linked {
			members[eventID] = append(members[eventID], id)
		}
	}
	for _, ids := range members {
		slices.SortFunc(ids, func(a, b golem.UUID) int { return strings.Compare(a.String(), b.String()) })
	}
	return members
}

func (f ledgerFixture) eventOf(t *testing.T, recordID golem.UUID) eventView {
	t.Helper()
	for _, event := range f.events(t) {
		if slices.Contains(event.records, recordID) {
			return event
		}
	}
	t.Fatalf("record %s belongs to no event", recordID)
	return eventView{}
}

func (f ledgerFixture) wipeEvents(t *testing.T) {
	t.Helper()
	if _, err := f.env.System.Events.DeleteMany(context.Background(), store.Events.UserID.Eq(f.user.ID)); err != nil {
		t.Fatalf("wipe events: %v", err)
	}
}

func (f ledgerFixture) mixedLedger(t *testing.T) {
	t.Helper()
	toSavings := ledgerLine("MOVE-OUT", "2026-11-03", "200.00", "DBIT", "Me", "VIR SEPA Epargne")
	toSavings.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	train := ledgerLine("SNCF-1", "2026-11-01", "40.00", "DBIT", "SNCF", "CARTE 01/11/26 SNCF")
	train.MerchantCategoryCode = railwayCode
	f.bankSends(t, f.current,
		train,
		ledgerLine("SNCF-2", "2026-11-09", "40.00", "CRDT", "SNCF", "SNCF REMBOURSEMENT"),
		ledgerLine("SALARY", "2026-11-28", "3000.00", "CRDT", "Employer SAS", "VIR SEPA SALAIRE"),
		ledgerLine("RON", "2026-11-12", "100.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"),
		toSavings,
	)
	f.bankSends(t, f.savings, ledgerLine("MOVE-IN", "2026-11-03", "200.00", "CRDT", "Me", "VIR SEPA Epargne"))
}

func TestRegroupLedgerWritesNothingTheSecondTime(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)

	first := fixture.regroup(t)
	again := fixture.regroup(t)

	if first.Inserted != 5 || first.Relinked != 6 {
		t.Fatalf("first regroup = %+v, want 5 events inserted and 6 records linked", first)
	}
	if again != (store.LedgerRegroup{}) {
		t.Fatalf("second regroup = %+v, want nothing written", again)
	}
}

func TestWipingEventsAndRegroupingGivesIdenticalEvents(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	before := fixture.events(t)

	fixture.wipeEvents(t)
	fixture.regroup(t)
	after := fixture.events(t)

	if len(before) != len(after) {
		t.Fatalf("regroup after a wipe gave %d events, want %d", len(after), len(before))
	}
	beforeFaces, afterFaces := map[golem.UUID]golem.UUID{}, map[golem.UUID]golem.UUID{}
	for i := range before {
		beforeFaces[before[i].id], afterFaces[after[i].id] = before[i].face, after[i].face
	}
	for i := range before {
		if want, got := before[i].withoutIdentity(beforeFaces), after[i].withoutIdentity(afterFaces); !reflect.DeepEqual(want, got) {
			t.Errorf("event %d differs after a wipe:\n want %+v\n  got %+v", i, want, got)
		}
	}
	refund := fixture.eventOf(t, fixture.recordID(t, fixture.current, "SNCF-2"))
	if refund.kind != store.EventRefund || refund.refundOf.Value != fixture.eventOf(t, fixture.recordID(t, fixture.current, "SNCF-1")).id {
		t.Fatalf("refund %+v is not linked to the SNCF purchase", refund)
	}
}

func TestRegroupLedgerStoresKindsCategoriesAndMembers(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	move := fixture.eventOf(t, fixture.recordID(t, fixture.current, "MOVE-OUT"))
	if move.kind != store.EventMove || len(move.records) != 2 || move.category.Valid || move.payeeKey != "" {
		t.Errorf("own move = %+v, want one uncategorised move of two records", move)
	}
	salary := fixture.eventOf(t, fixture.recordID(t, fixture.current, "SALARY"))
	if salary.kind != store.EventIncome || !salary.category.Valid {
		t.Errorf("salary = %+v, want categorised income", salary)
	}
	ron := fixture.eventOf(t, fixture.recordID(t, fixture.current, "RON"))
	if ron.kind != store.EventPurchase || ron.reason != store.CategoryReasonPerson || ron.payeeKey != "ronweasley" {
		t.Errorf("wire to Ron = %+v, want a purchase filed under People", ron)
	}
	purchase := fixture.eventOf(t, fixture.recordID(t, fixture.current, "SNCF-1"))
	refund := fixture.eventOf(t, fixture.recordID(t, fixture.current, "SNCF-2"))
	if purchase.reason != store.CategoryReasonCardCategory || refund.category != purchase.category {
		t.Errorf("purchase %+v and refund %+v, want the refund in the purchase's card category", purchase, refund)
	}
}

func TestAGonePendingRecordLeavesItsEvent(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	pending := ledgerLine("PEND-1", "2026-12-01", "9.99", "DBIT", "Shop", "CARTE 01/12/26 SHOP")
	pending.Status = "PDNG"
	fixture.bankSends(t, fixture.current, pending)
	fixture.regroup(t)
	recordID := fixture.recordID(t, fixture.current, "PEND-1")
	if event := fixture.eventOf(t, recordID); event.status != store.RecordPending {
		t.Fatalf("pending line made %+v, want a pending event", event)
	}

	fixture.env.Clock.Advance(time.Hour)
	fixture.bankSends(t, fixture.current)
	result := fixture.regroup(t)

	if events := fixture.events(t); len(events) != 0 {
		t.Fatalf("events after the pending line vanished = %+v, want none", events)
	}
	if result.Removed != 1 {
		t.Fatalf("regroup = %+v, want the pending event removed", result)
	}
	if members := fixture.eventMembers(t); len(members) != 0 {
		t.Fatalf("records still link to events: %+v", members)
	}
}

func TestEventIDStaysStableWhenASecondRecordJoins(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("ACC-1", "2026-12-02", "4.20", "DBIT", "VOLTA", "CARTE 01/12/26 VOLTA"))
	fixture.regroup(t)
	accountLine := fixture.recordID(t, fixture.current, "ACC-1")
	alone := fixture.eventOf(t, accountLine)

	cardLine := ledgerLine("CARD-1", "2026-12-03", "4.20", "DBIT", "VOLTA", "VOLTA")
	cardLine.TransactionDate = "2026-12-01"
	fixture.bankSends(t, fixture.card, cardLine)
	result := fixture.regroup(t)
	joined := fixture.eventOf(t, accountLine)

	if joined.id != alone.id || len(joined.records) != 2 {
		t.Fatalf("card copy joined as %+v, want event %s kept with both records", joined, alone.id)
	}
	if joined.face != fixture.recordID(t, fixture.card, "CARD-1") || joined.groupedBy != store.GroupedByCardCopy {
		t.Fatalf("joined event %+v, want the card line as face grouped as a card copy", joined)
	}
	if result.Inserted != 0 || result.Removed != 0 {
		t.Fatalf("regroup = %+v, want the event updated in place", result)
	}
}

func TestSyncRegroupsTheLedger(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 2))

	run := fixture.requestRun(t)
	if done := awaitSyncRun(t, env, run.id); done.status != store.SyncSucceeded {
		t.Fatalf("sync ended %s, want succeeded", done.status)
	}

	events := ledgerFixture{syncFixture: fixture}.events(t)
	if len(events) != 2 || events[0].kind != store.EventPurchase || len(events[0].records) != 1 {
		t.Fatalf("events after a sync = %+v, want two purchases of one record each", events)
	}
}

func TestRegroupEveryUserReportsWhatItWrote(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)

	users, first, err := store.RegroupEveryUser(context.Background(), fixture.env.System)
	if err != nil {
		t.Fatalf("regroup every user: %v", err)
	}
	_, again, err := store.RegroupEveryUser(context.Background(), fixture.env.System)
	if err != nil {
		t.Fatalf("regroup every user again: %v", err)
	}

	if users < 1 || first.Written() == 0 || again.Written() != 0 {
		t.Fatalf("users %d, first %+v, again %+v, want writes only the first time", users, first, again)
	}
}

func TestRegroupLedgerWritesMoreEventsThanOneTransactionMayTouch(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	lines := make([]enablebanking.TransactionEntry, 1201)
	for i := range lines {
		lines[i] = ledgerLine(fmt.Sprintf("R-%d", i), "2026-12-01", "12.50", "DBIT", "Shop", "CARTE 01/12/26 SHOP")
	}
	fixture.bankSends(t, fixture.current, lines...)

	first := fixture.regroup(t)
	again := fixture.regroup(t)

	if first.Inserted != 1201 || first.Relinked != 1201 || again != (store.LedgerRegroup{}) {
		t.Fatalf("regroups = %+v then %+v, want 1201 events written once", first, again)
	}
}

func TestRegroupRemovesADuplicateEventForTheSameFace(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("A", "2026-12-01", "12.00", "DBIT", "Bakery", "CARTE 01/12/26 BAKERY"))
	fixture.regroup(t)
	face := fixture.recordID(t, fixture.current, "A")
	amount, _ := golem.NewDecimal(12000, 3)
	day, _ := golem.NewDate(2026, time.December, 1)
	_, err := fixture.env.System.Events.Create(context.Background(), store.Events.Create(
		store.Events.UserID.Create(fixture.user.ID), store.Events.Kind.Create(store.EventPurchase), store.Events.MoveKind.Create(store.MoveNone),
		store.Events.Date.Create(day), store.Events.Week.Create(day), store.Events.Month.Create(day), store.Events.Amount.Create(amount),
		store.Events.Currency.Create("EUR"), store.Events.Direction.Create(store.DirectionDebit), store.Events.AccountID.Create(fixture.current.id),
		store.Events.FaceRecordID.Create(face), store.Events.CounterLabel.Create(""), store.Events.PayeeKey.Create("bakery"),
		store.Events.CategoryReason.Create(store.CategoryReasonNone), store.Events.GroupedBy.Create(store.GroupedByOtherMoneyOut),
		store.Events.Doubt.Create(store.DoubtNone), store.Events.Status.Create(store.RecordBooked), store.Events.Description.Create(""),
		store.Events.Counted.Create(true), store.Events.Spend.Create(amount), store.Events.Received.Create(golem.Decimal{}),
	))
	if err != nil {
		t.Fatalf("create a duplicate event: %v", err)
	}

	result := fixture.regroup(t)

	if events := fixture.events(t); len(events) != 1 || result.Removed != 1 {
		t.Fatalf("after regroup %d events remain (%+v), want the duplicate removed", len(events), result)
	}
}

func TestARegroupAfterAPartialFailureConvergesToTheCorrectGrouping(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	before := fixture.events(t)
	fixture.wipeEvents(t)
	execRawSQL(t, fixture.env, `CREATE TRIGGER "block_record_links" BEFORE UPDATE OF "event_id" ON "records" BEGIN SELECT RAISE(ABORT, 'record links blocked'); END`)

	if _, err := store.RegroupLedger(context.Background(), fixture.env.System, fixture.user.ID); err == nil {
		t.Fatal("regroup succeeded although linking records was blocked")
	}
	if half := fixture.events(t); len(half) == 0 {
		t.Fatal("the injected failure left no half-written events, so it did not interrupt the write")
	}
	execRawSQL(t, fixture.env, `DROP TRIGGER "block_record_links"`)
	fixture.regroup(t)
	after := fixture.events(t)

	if len(before) != len(after) {
		t.Fatalf("regroup after a partial failure gave %d events, want %d", len(after), len(before))
	}
	beforeFaces, afterFaces := map[golem.UUID]golem.UUID{}, map[golem.UUID]golem.UUID{}
	for i := range before {
		beforeFaces[before[i].id], afterFaces[after[i].id] = before[i].face, after[i].face
	}
	for i := range before {
		if want, got := before[i].withoutIdentity(beforeFaces), after[i].withoutIdentity(afterFaces); !reflect.DeepEqual(want, got) {
			t.Errorf("event %d differs after recovery:\n want %+v\n  got %+v", i, want, got)
		}
	}
	if again := fixture.regroup(t); again != (store.LedgerRegroup{}) {
		t.Fatalf("regroup after recovery = %+v, want nothing left to write", again)
	}
}

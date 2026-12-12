package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/recurring"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/gqlhandshake"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type recurringLedger struct {
	env     *storetest.Env
	owner   storetest.TestUser
	account golem.UUID
	count   int
}

type recurringEntry struct {
	payee     string
	date      string
	amount    string
	direction store.Direction
	pending   bool
}

func newRecurringLedger(t *testing.T, env *storetest.Env, owner storetest.TestUser) *recurringLedger {
	t.Helper()
	ctx := context.Background()
	session, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("session-"+owner.Username),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key"),
		store.Accounts.ExternalID.Create("ext-"+owner.Username), store.Accounts.IBAN.Create("FR76"+owner.Username),
		store.Accounts.Name.Create("Checking"), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")),
		store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	return &recurringLedger{env: env, owner: owner, account: accountID}
}

func (l *recurringLedger) book(t *testing.T, entries ...recurringEntry) []golem.UUID {
	t.Helper()
	references := make([]string, len(entries))
	lines := make([]enablebanking.TransactionEntry, len(entries))
	for i, entry := range entries {
		l.count++
		indicator := "DBIT"
		if entry.direction == store.DirectionCredit {
			indicator = "CRDT"
		}
		references[i] = fmt.Sprintf("%s-%d", l.owner.Username, l.count)
		lines[i] = ledgerLine(references[i], entry.date, entry.amount, indicator, entry.payee, entry.payee)
		if entry.pending {
			lines[i].Status = "PDNG"
		}
	}
	ctx := context.Background()
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: l.env.Clock.Now()}
	if _, err := store.IngestRecords(ctx, l.env.System, l.owner.ID, l.account, fetch); err != nil {
		t.Fatalf("book: %v", err)
	}
	if _, err := store.RegroupLedger(ctx, l.env.System, l.owner.ID); err != nil {
		t.Fatalf("regroup: %v", err)
	}
	return l.eventsOf(t, references)
}

func (l *recurringLedger) eventsOf(t *testing.T, references []string) []golem.UUID {
	t.Helper()
	rows, err := l.env.System.Records.FindMany(context.Background(),
		store.Records.Where(store.Records.AccountID.Eq(l.account).And(store.Records.EntryReference.In(references...))),
		store.Records.Select(store.Records.EntryReference, store.Records.EventID))
	if err != nil {
		t.Fatalf("read booked records: %v", err)
	}
	events := make(map[string]golem.UUID, len(rows))
	for _, row := range rows {
		reference, _ := golem.Value(row, store.Records.EntryReference).Get()
		events[reference], _ = golem.Value(row, store.Records.EventID).Get()
	}
	ids := make([]golem.UUID, len(references))
	for i, reference := range references {
		ids[i] = events[reference]
	}
	return ids
}

func (l *recurringLedger) reconcile(t *testing.T) {
	t.Helper()
	err := l.env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.ReconcileRecurring(context.Background(), tx, l.owner.ID)
	})
	if err != nil {
		t.Fatalf("reconcile recurring: %v", err)
	}
}

type recurringSeriesView struct {
	id          golem.UUID
	payee       string
	amount      string
	frequency   store.RecurringFrequency
	status      store.RecurringStatus
	origin      store.RecurringOrigin
	lastSeen    string
	occurrences int32
}

func recurringSeriesOf(t *testing.T, caller *store.Caller[store.Principal]) []recurringSeriesView {
	t.Helper()
	rows, err := caller.RecurringSerieses.FindMany(context.Background(),
		store.RecurringSerieses.Where(golem.All[store.RecurringSeries]()),
		store.RecurringSerieses.OrderBy(store.RecurringSerieses.PayeeKey.Asc(), store.RecurringSerieses.Amount.Asc()),
		store.RecurringSerieses.Select(store.RecurringSerieses.ID, store.RecurringSerieses.PayeeKey, store.RecurringSerieses.Amount,
			store.RecurringSerieses.Frequency, store.RecurringSerieses.Status, store.RecurringSerieses.Origin, store.RecurringSerieses.LastSeen, store.RecurringSerieses.Occurrences))
	if err != nil {
		t.Fatalf("read series: %v", err)
	}
	views := make([]recurringSeriesView, 0, len(rows))
	for _, row := range rows {
		id, _ := golem.Value(row, store.RecurringSerieses.ID).Get()
		payee, _ := golem.Value(row, store.RecurringSerieses.PayeeKey).Get()
		amount, _ := golem.Value(row, store.RecurringSerieses.Amount).Get()
		frequency, _ := golem.Value(row, store.RecurringSerieses.Frequency).Get()
		status, _ := golem.Value(row, store.RecurringSerieses.Status).Get()
		origin, _ := golem.Value(row, store.RecurringSerieses.Origin).Get()
		lastSeen, _ := golem.Value(row, store.RecurringSerieses.LastSeen).Get()
		occurrences, _ := golem.Value(row, store.RecurringSerieses.Occurrences).Get()
		views = append(views, recurringSeriesView{id: id, payee: payee, amount: amount.String(), frequency: frequency, status: status, origin: origin, lastSeen: lastSeen.String(), occurrences: occurrences})
	}
	return views
}

func monthly(payee, amount string, dates ...string) []recurringEntry {
	entries := make([]recurringEntry, 0, len(dates))
	for _, date := range dates {
		entries = append(entries, recurringEntry{payee: payee, date: date, amount: amount})
	}
	return entries
}

func TestReconcileCreatesTheDetectedSeriesOnceAndIsStableWhenRepeated(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	caller := env.Caller(t, alice, store.ScopeRead)

	ledger.reconcile(t)
	first := recurringSeriesOf(t, caller)
	ledger.reconcile(t)
	second := recurringSeriesOf(t, caller)

	if len(first) != 1 {
		t.Fatalf("series after first reconcile = %d, want 1", len(first))
	}
	got := first[0]
	if got.payee != "netflix" || got.amount != "7" || got.frequency != store.RecurringMonthly ||
		got.status != store.RecurringActive || got.origin != store.RecurringDetected || got.lastSeen != "2026-11-05" || got.occurrences != 3 {
		t.Fatalf("series = %+v", got)
	}
	if len(second) != 1 || second[0] != got {
		t.Fatalf("a repeated reconcile changed the series: %+v", second)
	}
}

func TestReconcileWritesNothingWhenNothingChanged(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	versionOf := func() int64 {
		rows, err := env.System.RecurringSerieses.FindMany(context.Background(), store.RecurringSerieses.Where(golem.All[store.RecurringSeries]()), store.RecurringSerieses.Select(store.RecurringSerieses.GolemVersion))
		if err != nil || len(rows) != 1 {
			t.Fatalf("read version: %d rows, error %v", len(rows), err)
		}
		version, _ := golem.Value(rows[0], store.RecurringSerieses.GolemVersion).Get()
		return version
	}
	before := versionOf()

	ledger.reconcile(t)

	if after := versionOf(); after != before {
		t.Fatalf("row version moved from %d to %d on an unchanged reconcile", before, after)
	}
}

func TestReconcileKeepsTwoAmountsOfOneMerchantAsTwoSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("apple", "0.99", "2026-09-03", "2026-10-03", "2026-11-03")...)
	ledger.book(t, monthly("apple", "9.99", "2026-09-17", "2026-10-17", "2026-11-17")...)

	ledger.reconcile(t)

	series := recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead))
	if len(series) != 2 || series[0].amount != "0.99" || series[1].amount != "9.99" {
		t.Fatalf("series = %+v, want one at 0.99 and one at 9.99", series)
	}
}

func TestReconcileContinuesTheSameRowThroughANewPrice(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("spotify", "9.99", "2026-09-01", "2026-10-01", "2026-11-01")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	original := recurringSeriesOf(t, caller)

	ledger.book(t, monthly("spotify", "10.99", "2026-12-01")...)
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id != original[0].id {
		t.Fatalf("series = %+v, want the original row %v to continue", series, original[0].id)
	}
	if series[0].amount != "10.99" || series[0].occurrences != 4 || series[0].lastSeen != "2026-12-01" {
		t.Fatalf("series after the newest payment at a new price = %+v, want 10.99", series[0])
	}
}

func TestReconcileDropsADetectedSeriesThatStoppedButKeepsADismissedOne(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("oldgym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.book(t, monthly("oldpool", "20.00", "2026-09-12", "2026-10-12", "2026-11-12")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	pool := recurringSeriesOf(t, caller)[1]
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: pool.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	env.Clock.Advance(90 * 24 * time.Hour)
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].payee != "oldpool" || series[0].status != store.RecurringDismissed {
		t.Fatalf("series = %+v, want only the dismissed oldpool", series)
	}
}

func TestReconcileNeverRevivesADismissedSeriesWhenItKeepsRecurring(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-03", "2026-10-03", "2026-11-03")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	seriesID := recurringSeriesOf(t, caller)[0].id
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	ledger.book(t, monthly("netflix", "7.00", "2026-12-03")...)
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id != seriesID || series[0].status != store.RecurringDismissed {
		t.Fatalf("series = %+v, want the original row to stay dismissed", series)
	}
}

func TestMarkRecurringCreatesAUserSeriesWithTheChosenFrequency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("rent", "850.00", "2026-10-01", "2026-11-01")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("mark: %v", err)
	}

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v", series)
	}
	got := series[0]
	if got.origin != store.RecurringUser || got.status != store.RecurringActive ||
		got.frequency != store.RecurringMonthly || got.amount != "850" || got.lastSeen != "2026-11-01" || got.occurrences != 2 {
		t.Fatalf("series = %+v", got)
	}
}

func TestUserFrequencyAndOriginSurviveReconcile(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringQuarterly}); err != nil {
		t.Fatalf("mark: %v", err)
	}

	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v, want the user series to absorb the detected one", series)
	}
	if series[0].origin != store.RecurringUser || series[0].frequency != store.RecurringQuarterly || series[0].occurrences != 1 {
		t.Fatalf("series = %+v", series[0])
	}
}

func TestMarkRecurringReplacesAMatchingDismissedSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	dismissed := recurringSeriesOf(t, caller)[0]
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: dismissed.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[2], Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("mark: %v", err)
	}

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id == dismissed.id || series[0].status != store.RecurringActive || series[0].origin != store.RecurringUser {
		t.Fatalf("series = %+v, want one new active user series", series)
	}
}

func TestR6AVaryingBillMarkedByHandIsTrackedEveryMonth(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t,
		recurringEntry{payee: "edf", date: "2026-08-12", amount: "84.10"}, recurringEntry{payee: "edf", date: "2026-09-14", amount: "61.75"},
		recurringEntry{payee: "edf", date: "2026-10-11", amount: "47.30"})
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	if detected := recurringSeriesOf(t, caller); len(detected) != 0 {
		t.Fatalf("a bill varying by more than 10%% was detected: %+v", detected)
	}

	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("mark: %v", err)
	}
	ledger.book(t, recurringEntry{payee: "edf", date: "2026-11-12", amount: "52.90"})
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].origin != store.RecurringUser || series[0].amount != "52.9" || series[0].lastSeen != "2026-11-12" || series[0].occurrences != 4 {
		t.Fatalf("series = %+v, want the marked bill to follow its latest payment", series)
	}
}

func (l *recurringLedger) samePayee(t *testing.T, payeeKey, sameAs string) {
	t.Helper()
	caller := l.env.Caller(t, l.owner, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.SamePayee, store.SamePayeeArgs{PayeeKey: payeeKey, SameAs: sameAs}); err != nil {
		t.Fatalf("same payee %s as %s: %v", payeeKey, sameAs, err)
	}
}

func TestR6ADismissalSurvivesAPayeeMerge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("anthropicireland", "216.00", "2026-09-28", "2026-10-28", "2026-11-28")...)
	ledger.book(t, monthly("anthropic", "54.00", "2026-11-02")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	dismissed := recurringSeriesOf(t, caller)[0]
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: dismissed.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	ledger.samePayee(t, "anthropicireland", "anthropic")
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id != dismissed.id || series[0].payee != "anthropic" || series[0].status != store.RecurringDismissed {
		t.Fatalf("series = %+v, want the dismissed row to follow the merge to anthropic", series)
	}
}

func TestR6AMarkSurvivesAPayeeMerge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("anthropicireland", "216.00", "2026-09-28", "2026-10-28")...)
	ledger.book(t, monthly("anthropic", "54.00", "2026-10-02")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("mark: %v", err)
	}
	marked := recurringSeriesOf(t, caller)[0]

	ledger.samePayee(t, "anthropicireland", "anthropic")
	ledger.book(t, monthly("anthropic", "216.00", "2026-11-28")...)
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id != marked.id || series[0].payee != "anthropic" || series[0].origin != store.RecurringUser {
		t.Fatalf("series = %+v, want the marked row to follow the merge to anthropic", series)
	}
	if series[0].amount != "216" || series[0].lastSeen != "2026-11-28" || series[0].occurrences != 3 {
		t.Fatalf("series = %+v, want the merged payments tracked", series[0])
	}
}

func TestMarkRecurringUpdatesAUserSeriesInPlaceAndReactivatesIt(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	ctx := context.Background()
	if _, err := store.Mutate(ctx, caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("first mark: %v", err)
	}
	first := recurringSeriesOf(t, caller)[0]
	if _, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: first.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	if _, err := store.Mutate(ctx, caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[2], Frequency: store.RecurringQuarterly}); err != nil {
		t.Fatalf("second mark: %v", err)
	}

	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].id != first.id {
		t.Fatalf("series = %+v, want the same row %s updated in place", series, first.id)
	}
	if series[0].status != store.RecurringActive || series[0].frequency != store.RecurringQuarterly || series[0].origin != store.RecurringUser {
		t.Fatalf("series = %+v, want active quarterly user series", series[0])
	}
}

func TestMarkRecurringRefusesIncome(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, recurringEntry{payee: "employer", date: "2026-11-01", amount: "2000.00", direction: store.DirectionCredit})

	_, err := store.Mutate(context.Background(), env.Caller(t, alice, store.ScopeReadWrite), store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly})

	failure := recurringError(t, err)
	if failure.Reason != "NOT_A_PURCHASE" {
		t.Fatalf("reason = %q, want NOT_A_PURCHASE (error %v)", failure.Reason, err)
	}
}

func recurringError(t *testing.T, err error) *golem.Error {
	t.Helper()
	var failure *golem.Error
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a golem error", err)
	}
	return failure
}

func TestRecurringWritesNeedAReadWriteCredential(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	seriesID := recurringSeriesOf(t, caller)[0].id
	ctx := context.Background()

	if _, err := store.Mutate(ctx, caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("markRecurring with read scope: %v, want FORBIDDEN", err)
	}
	if _, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("dismissRecurring with read scope: %v, want FORBIDDEN", err)
	}
	if _, err := store.Mutate(ctx, caller, store.RestoreRecurring, store.RestoreRecurringArgs{SeriesID: seriesID}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("restoreRecurring with read scope: %v, want FORBIDDEN", err)
	}
}

func TestDismissAndRestoreFlipTheStatus(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	seriesID := recurringSeriesOf(t, caller)[0].id
	ctx := context.Background()

	if _, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	dismissed := recurringSeriesOf(t, caller)[0].status
	if _, err := store.Mutate(ctx, caller, store.RestoreRecurring, store.RestoreRecurringArgs{SeriesID: seriesID}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	restored := recurringSeriesOf(t, caller)[0].status

	if dismissed != store.RecurringDismissed || restored != store.RecurringActive {
		t.Fatalf("statuses = %q then %q", dismissed, restored)
	}
}

func TestRecurringSeriesOfAnotherUserIsInvisibleAndUntouchable(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceLedger := newRecurringLedger(t, env, alice)
	bobLedger := newRecurringLedger(t, env, bob)
	aliceLedger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	bobIDs := bobLedger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	aliceLedger.reconcile(t)
	bobLedger.reconcile(t)
	aliceCaller := env.Caller(t, alice, store.ScopeReadWrite)
	bobSeries := recurringSeriesOf(t, env.Caller(t, bob, store.ScopeRead))
	ctx := context.Background()

	seen := recurringSeriesOf(t, aliceCaller)
	_, dismissErr := store.Mutate(ctx, aliceCaller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: bobSeries[0].id})
	_, markErr := store.Mutate(ctx, aliceCaller, store.MarkRecurring, store.MarkRecurringArgs{EventID: bobIDs[0], Frequency: store.RecurringMonthly})

	if len(seen) != 1 || seen[0].payee != "netflix" {
		t.Fatalf("alice sees %+v", seen)
	}
	if !errors.Is(dismissErr, golem.CodeNotFound) {
		t.Fatalf("dismissing another user's series: %v, want NOT_FOUND", dismissErr)
	}
	if !errors.Is(markErr, golem.CodeNotFound) {
		t.Fatalf("marking another user's event: %v, want NOT_FOUND", markErr)
	}
	if got := recurringSeriesOf(t, env.Caller(t, bob, store.ScopeRead)); len(got) != 1 || got[0].status != store.RecurringActive {
		t.Fatalf("bob's series changed: %+v", got)
	}
}

func TestReconcileLeavesOtherUsersSeriesAlone(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceLedger := newRecurringLedger(t, env, alice)
	bobLedger := newRecurringLedger(t, env, bob)
	bobLedger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	bobLedger.reconcile(t)

	aliceLedger.reconcile(t)

	if got := recurringSeriesOf(t, env.Caller(t, bob, store.ScopeRead)); len(got) != 1 || got[0].payee != "gym" {
		t.Fatalf("bob's series after alice's reconcile: %+v", got)
	}
}

func TestEveryDetectorVocabularyValueIsAStoredEnumValue(t *testing.T) {
	stored := map[string]bool{
		string(store.RecurringMonthly): true, string(store.RecurringQuarterly): true, string(store.RecurringYearly): true,
	}
	for _, value := range []string{string(recurring.Monthly), string(recurring.Quarterly), string(recurring.Yearly)} {
		if !stored[value] {
			t.Errorf("detector value %q is not a stored enum value", value)
		}
	}
}

func recurringGraphQL(t *testing.T, env *storetest.Env, user storetest.TestUser, query string) string {
	t.Helper()
	return graphQLResponse(t, env, user, query, nil)
}

func graphQLResponse(t *testing.T, env *storetest.Env, user storetest.TestUser, query string, variables map[string]any) string {
	t.Helper()
	server, err := env.App.GraphQL(store.GraphQLConfig[store.Principal]{
		PrincipalFromContext: func(context.Context) (store.Principal, bool) {
			return store.InternalPrincipal(user.ID, store.ScopeRead), true
		},
		ReportInternalError: func(_ context.Context, err error) { t.Errorf("graphql internal error: %v", err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	body, err := gqlhandshake.Body(env.App.DataIncarnation().String(), query, variables)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/graphql", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder.Body.String()
}

func TestSeriesNextExpectedIsComputedInCalendarUnitsOverGraphQL(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("rent", "850.00", "2026-11-30", "2026-12-31", "2027-01-31")...)
	env.Clock.Advance(68 * 24 * time.Hour)
	ledger.reconcile(t)

	response := recurringGraphQL(t, env, alice, `{ recurringSeries { payeeKey frequency lastSeen nextExpected } }`)

	if !strings.Contains(response, `"nextExpected":"2027-02-28"`) {
		t.Fatalf("response = %s, want nextExpected 2027-02-28 (31 Jan + 1 month clamped)", response)
	}
}

func TestASamePayeeCorrectionMovesTheSeriesToTheNewKeyWithoutASync(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("anthropicireland", "216.00", "2026-09-28", "2026-10-28", "2026-11-28")...)
	ledger.book(t, monthly("anthropic", "54.00", "2026-11-02")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	before := recurringSeriesOf(t, caller)

	ledger.samePayee(t, "anthropicireland", "anthropic")

	after := recurringSeriesOf(t, caller)
	if len(before) != 1 || len(after) != 1 || after[0].id != before[0].id || after[0].payee != "anthropic" {
		t.Fatalf("series before %+v, after %+v: want the same row moved to anthropic by the correction alone", before, after)
	}
}

func TestMarkRecurringRefusesAPendingPurchase(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, recurringEntry{payee: "netflix", date: "2026-12-03", amount: "7.00", pending: true})
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	_, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringMonthly})

	if failure := recurringError(t, err); failure.Reason != "NOT_BOOKED" {
		t.Fatalf("reason = %q, want NOT_BOOKED (error %v)", failure.Reason, err)
	}
	if series := recurringSeriesOf(t, caller); len(series) != 0 {
		t.Fatalf("series = %+v, want none", series)
	}
}

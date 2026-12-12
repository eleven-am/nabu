package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func seriesOfEvent(t *testing.T, caller *store.Caller[store.Principal], eventID golem.UUID) (golem.UUID, bool) {
	t.Helper()
	row, err := store.RecurringSeriesOfEvent(context.Background(), caller, store.RecurringSeriesOfEventArgs{EventID: eventID})
	if err != nil {
		t.Fatalf("recurringSeriesOfEvent: %v", err)
	}
	if row == nil {
		return golem.UUID{}, false
	}
	id, _ := golem.Value(*row, store.RecurringSerieses.ID).Get()
	return id, true
}

func TestTheSeriesOfAUsageChargeIsNoneAndOfAFullPriceChargeIsTheSubscription(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	subscription := bookAnthropicSubscriptionAmongUsage(t, ledger)
	usage := ledger.book(t, recurringEntry{payee: "anthropic", date: "2026-12-02", amount: "54.00"})
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, subscription[0])
	marked := markedSeriesOf(t, caller)

	if id, found := seriesOfEvent(t, caller, usage[0]); found {
		t.Fatalf("series of the 54 usage charge = %v, want none", id)
	}
	if id, found := seriesOfEvent(t, caller, subscription[1]); !found || id != marked.id {
		t.Fatalf("series of the 216 charge = %v (found %v), want the marked subscription %v", id, found, marked.id)
	}
	if id, found := seriesOfEvent(t, env.Caller(t, env.AddUser(t, "bob", store.RoleMember), store.ScopeRead), subscription[1]); found {
		t.Fatalf("another user sees series %v of alice's charge, want none", id)
	}
}

func TestRecurringSeriesOfEventIsServedOverGraphQL(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)

	response := graphQLResponse(t, env, alice, `query($id: UUID!) { recurringSeriesOfEvent(eventId: $id) { pricing standing amount } }`, map[string]any{"id": ids[2].String()})

	if !strings.Contains(response, `"pricing":"fixed"`) || !strings.Contains(response, `"standing":"due"`) {
		t.Fatalf("response = %s, want the fixed, due netflix series", response)
	}
}

func TestACancelledMarkedSeriesIsEndedAndHasNoUpcomingBill(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("gym", "30.00", "2026-08-10", "2026-09-10")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, ids[0])

	if marked := markedSeriesOf(t, caller); marked.occurrences != 2 || marked.lastSeen != "2026-09-10" {
		t.Fatalf("marked = %+v, want both gym payments", marked)
	}
	if response := recurringGraphQL(t, env, alice, `{ recurringSeries { standing } }`); !strings.Contains(response, `"standing":"ended"`) {
		t.Fatalf("response = %s, want the series ended 85 days after its last payment", response)
	}
	if bills := upcomingBillsOf(t, env, alice); len(bills) != 0 {
		t.Fatalf("bills = %+v, want none for an ended series", bills)
	}
}

func bookApplePayments(t *testing.T, ledger *recurringLedger) (yearly []golem.UUID) {
	t.Helper()
	ledger.book(t, monthly("apple", "2.99", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.book(t, monthly("apple", "19.95", "2026-08-20", "2026-09-20", "2026-10-20", "2026-11-20")...)
	ledger.book(t, recurringEntry{payee: "apple", date: "2026-10-11", amount: "0.99"})
	return ledger.book(t, monthly("apple", "39.99", "2025-09-18", "2026-09-18")...)
}

func seriesByAmount(t *testing.T, caller *store.Caller[store.Principal]) map[string]recurringSeriesView {
	t.Helper()
	byAmount := map[string]recurringSeriesView{}
	for _, series := range recurringSeriesOf(t, caller) {
		byAmount[series.amount] = series
	}
	return byAmount
}

func TestMarkingAYearlyChargeReplacesOnlyItsDetectedRowAndKeepsThePayeesOtherRows(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	yearly := bookApplePayments(t, ledger)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	before := seriesByAmount(t, caller)
	if len(before) != 3 {
		t.Fatalf("detected = %+v, want iCloud, Apple One and the yearly charge", before)
	}
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: before["19.95"].id}); err != nil {
		t.Fatalf("dismiss Apple One: %v", err)
	}

	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: yearly[1], Frequency: store.RecurringYearly}); err != nil {
		t.Fatalf("mark yearly: %v", err)
	}

	after := seriesByAmount(t, caller)
	if len(after) != 3 {
		t.Fatalf("series = %+v, want three", after)
	}
	if after["2.99"].id != before["2.99"].id || after["19.95"].id != before["19.95"].id || after["19.95"].status != store.RecurringDismissed {
		t.Fatalf("series = %+v, want iCloud and the Apple One dismissal untouched from %+v", after, before)
	}
	if got := after["39.99"]; got.id == before["39.99"].id || got.origin != store.RecurringUser || got.frequency != store.RecurringYearly || got.occurrences != 2 {
		t.Fatalf("yearly = %+v, want a marked row replacing the detected %v", got, before["39.99"].id)
	}
}

func TestTwoMarksAtOnePayeeGiveTwoMarkedRows(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	iCloud := ledger.book(t, monthly("apple", "2.99", "2026-09-05", "2026-10-05", "2026-11-05")...)
	appleOne := ledger.book(t, monthly("apple", "19.95", "2026-09-20", "2026-10-20", "2026-11-20")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	markMonthly(t, caller, iCloud[0])
	markMonthly(t, caller, appleOne[0])

	series := seriesByAmount(t, caller)
	if series["2.99"].origin != store.RecurringUser || series["19.95"].origin != store.RecurringUser || len(series) != 2 {
		t.Fatalf("series = %+v, want two marked rows", series)
	}
}

package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func markedSeriesOf(t *testing.T, caller *store.Caller[store.Principal]) recurringSeriesView {
	t.Helper()
	var marked []recurringSeriesView
	for _, series := range recurringSeriesOf(t, caller) {
		if series.origin == store.RecurringUser {
			marked = append(marked, series)
		}
	}
	if len(marked) != 1 {
		t.Fatalf("marked series = %+v, want one", marked)
	}
	return marked[0]
}

func markMonthly(t *testing.T, caller *store.Caller[store.Principal], eventID golem.UUID) {
	t.Helper()
	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: eventID, Frequency: store.RecurringMonthly}); err != nil {
		t.Fatalf("mark: %v", err)
	}
}

func bookAnthropicSubscriptionAmongUsage(t *testing.T, ledger *recurringLedger) []golem.UUID {
	t.Helper()
	subscription := ledger.book(t, monthly("anthropic", "216.00", "2026-10-24", "2026-11-28")...)
	ledger.book(t,
		recurringEntry{payee: "anthropic", date: "2026-10-02", amount: "54.00"},
		recurringEntry{payee: "anthropic", date: "2026-10-15", amount: "51.88"},
		recurringEntry{payee: "anthropic", date: "2026-11-07", amount: "60.00"})
	return subscription
}

func TestMarkingASubscriptionAmongUsageChargesKeepsItsPriceThroughALaterUsageCharge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	subscription := bookAnthropicSubscriptionAmongUsage(t, ledger)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	markMonthly(t, caller, subscription[0])

	if got := markedSeriesOf(t, caller); got.amount != "216" || got.lastSeen != "2026-11-28" || got.occurrences != 2 {
		t.Fatalf("marked = %+v, want 216 paid twice, last on 2026-11-28", got)
	}
	ledger.book(t, recurringEntry{payee: "anthropic", date: "2026-12-02", amount: "54.00"})
	ledger.reconcile(t)
	if got := markedSeriesOf(t, caller); got.amount != "216" || got.lastSeen != "2026-11-28" || got.occurrences != 2 {
		t.Fatalf("refreshed = %+v, want 216 kept after a later 54 usage charge", got)
	}
}

func TestRecurringPaymentsOfAMarkedSubscriptionListOnlyItsPriceBand(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	subscription := bookAnthropicSubscriptionAmongUsage(t, ledger)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, subscription[0])

	got := recurringPaymentIDs(t, caller, markedSeriesOf(t, caller).id)

	slices.Reverse(subscription)
	if !slices.Equal(got, subscription) {
		t.Fatalf("payments = %v, want only the 216 charges %v", got, subscription)
	}
}

func TestAMarkedSubscriptionKeepsItsConfirmedPriceChangeAcrossRefreshes(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("spotify", "10.99", "2026-07-08", "2026-08-08")...)
	ledger.book(t, recurringEntry{payee: "spotify", date: "2026-08-20", amount: "2.50"})
	ledger.book(t, monthly("spotify", "13.99", "2026-09-08", "2026-10-08")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, ids[0])

	ledger.reconcile(t)
	ledger.reconcile(t)

	if got := markedSeriesOf(t, caller); got.amount != "13.99" || got.lastSeen != "2026-10-08" || got.occurrences != 4 {
		t.Fatalf("marked = %+v, want 13.99 continuing the four subscription payments", got)
	}
}

func TestRecurringPaymentsIsInvalidatedByReMarkingAtAnotherFrequency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, ids[0])
	marked := markedSeriesOf(t, caller)
	publishEvents(t, env)
	stream, err := store.OpenRecurringPaymentsInvalidations(context.Background(), env.Caller(t, alice, store.ScopeRead), marked.id)
	if err != nil {
		t.Fatalf("open recurringPayments invalidations: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close() })

	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: ids[0], Frequency: store.RecurringQuarterly}); err != nil {
		t.Fatalf("re-mark quarterly: %v", err)
	}
	remarked := markedSeriesOf(t, caller)
	if remarked.id != marked.id || remarked.frequency != store.RecurringQuarterly || remarked.amount != marked.amount || remarked.lastSeen != "2026-09-10" || remarked.occurrences != 1 {
		t.Fatalf("re-marked = %+v, want %+v followed quarterly from its anchor alone", remarked, marked)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("recurringPayments was not invalidated by a frequency change")
	}
}

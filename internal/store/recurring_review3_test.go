package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDismissingOneSubscriptionLeavesAnotherOfTheSamePayeeAtAnotherPrice(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("apple", "2.99", "2026-09-03", "2026-10-03", "2026-11-03")...)
	ledger.book(t, monthly("apple", "10.99", "2026-09-17", "2026-10-17", "2026-11-17")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	icloud := recurringSeriesOf(t, caller)[0]
	if _, err := store.Mutate(context.Background(), caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: icloud.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	ledger.book(t, monthly("apple", "2.99", "2026-12-03")...)
	ledger.book(t, monthly("apple", "10.99", "2026-12-17")...)
	ledger.reconcile(t)

	series := recurringSeriesOf(t, caller)
	if len(series) != 2 || series[0].id != icloud.id || series[0].status != store.RecurringDismissed ||
		series[1].amount != "10.99" || series[1].status != store.RecurringActive {
		t.Fatalf("series = %+v, want iCloud dismissed and Apple Music still tracked", series)
	}
}

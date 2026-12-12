package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func recurringPaymentIDs(t *testing.T, caller *store.Caller[store.Principal], seriesID golem.UUID) []golem.UUID {
	t.Helper()
	rows, err := store.EveryPage(context.Background(), caller, store.RecurringPayments, store.RecurringPaymentsArgs{SeriesID: seriesID})
	if err != nil {
		t.Fatalf("recurring payments: %v", err)
	}
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		ids[i], _ = golem.Value(row, store.Events.ID).Get()
	}
	return ids
}

func monthlyDates(first time.Time, count int) []string {
	dates := make([]string, count)
	for i := range dates {
		dates[i] = first.AddDate(0, i, 0).Format(time.DateOnly)
	}
	return dates
}

func TestRecurringPaymentsListsTheSeriesPaymentsNewestFirstWithoutOtherPurchases(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	members := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.book(t, monthly("netflix", "39.00", "2026-10-20")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v, want one", series)
	}

	got := recurringPaymentIDs(t, caller, series[0].id)

	slices.Reverse(members)
	if !slices.Equal(got, members) {
		t.Fatalf("payments = %v, want %v", got, members)
	}
}

func TestRecurringPaymentsOfAnotherUsersSeriesAreEmpty(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	bobLedger := newRecurringLedger(t, env, bob)
	bobLedger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	bobLedger.reconcile(t)
	bobSeries := recurringSeriesOf(t, env.Caller(t, bob, store.ScopeRead))
	if len(bobSeries) != 1 {
		t.Fatalf("bob's series = %+v, want one", bobSeries)
	}

	got := recurringPaymentIDs(t, env.Caller(t, alice, store.ScopeRead), bobSeries[0].id)

	if len(got) != 0 {
		t.Fatalf("alice read %d of bob's payments", len(got))
	}
}

func TestRecurringPaymentsListEveryPaymentNewestFirst(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	members := ledger.book(t, monthly("netflix", "7.00", monthlyDates(time.Date(2016, time.July, 5, 0, 0, 0, 0, time.UTC), 125)...)...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	series := recurringSeriesOf(t, caller)
	if len(series) != 1 || series[0].occurrences != 125 {
		t.Fatalf("series = %+v, want one of 125 payments", series)
	}

	got := recurringPaymentIDs(t, caller, series[0].id)

	slices.Reverse(members)
	if !slices.Equal(got, members) {
		t.Fatalf("payments = %d, want all %d newest first", len(got), len(members))
	}
}

func TestRecurringPaymentsOfASeriesPaidLateStillListItsPaymentsBeforeTheNextSync(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC)))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	members := ledger.book(t, monthly("gym", "30.00", "2026-08-28", "2026-09-28", "2026-10-28")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v, want one", series)
	}
	env.Clock.Advance(26 * 24 * time.Hour)

	got := recurringPaymentIDs(t, caller, series[0].id)

	slices.Reverse(members)
	if !slices.Equal(got, members) {
		t.Fatalf("payments on 2026-12-01 = %v, want %v", got, members)
	}
}

func TestRecurringPaymentsOfASeriesARefreshRemovedAreEmpty(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC)))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("gym", "30.00", "2026-08-28", "2026-09-28", "2026-10-28")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v, want one", series)
	}
	env.Clock.Advance(70 * 24 * time.Hour)
	ledger.reconcile(t)
	if remaining := recurringSeriesOf(t, caller); len(remaining) != 0 {
		t.Fatalf("series after the refresh = %+v, want none", remaining)
	}

	if got := recurringPaymentIDs(t, caller, series[0].id); len(got) != 0 {
		t.Fatalf("payments of the removed series = %v, want none", got)
	}
}

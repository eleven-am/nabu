package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func timingOf(t *testing.T, caller *store.Caller[store.Principal], seriesID golem.UUID) store.RecurringTiming {
	t.Helper()
	ctx := context.Background()
	row, err := caller.RecurringSerieses.FindUnique(ctx, store.RecurringSerieses.ByID.Value(seriesID), store.RecurringSerieses.Select(store.RecurringSerieses.LastSeen, store.RecurringSerieses.Frequency))
	if err != nil {
		t.Fatalf("read series: %v", err)
	}
	timing, err := store.RecurringSeries{}.Timing(ctx, row, store.RecurringSeriesFieldArgs{})
	if err != nil {
		t.Fatalf("timing: %v", err)
	}
	return timing
}

func TestTheMonthPlanOfASeriesTurnsOverAtMidnightOfTheFirst(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "9.99", "2026-10-01", "2026-11-01", "2026-12-01")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)
	series := recurringSeriesOf(t, caller)
	if len(series) != 1 {
		t.Fatalf("series = %+v, want netflix", series)
	}

	if got := timingOf(t, caller, series[0].id); got != store.RecurringTiming("paid") {
		t.Fatalf("on 31 December: %s, want paid this month and next due in January", got)
	}
	env.Clock.Advance(2 * time.Minute)
	if got := timingOf(t, caller, series[0].id); got != store.RecurringTiming("upcoming") {
		t.Fatalf("on 1 January: %s, want due this month and not yet paid", got)
	}
}

package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type storedPriceChange struct {
	previous  string
	changedOn string
	present   bool
}

func priceChangeOf(t *testing.T, env *storetest.Env, owner storetest.TestUser) storedPriceChange {
	t.Helper()
	rows, err := env.Caller(t, owner, store.ScopeRead).RecurringSerieses.FindMany(context.Background(),
		store.RecurringSerieses.Where(golem.All[store.RecurringSeries]()),
		store.RecurringSerieses.Select(store.RecurringSerieses.PreviousAmount, store.RecurringSerieses.PriceChangedOn))
	if err != nil || len(rows) != 1 {
		t.Fatalf("read price change: %v rows=%d", err, len(rows))
	}
	previous, hasPrevious := golem.Value(rows[0], store.RecurringSerieses.PreviousAmount).Get()
	changedOn, hasChangedOn := golem.Value(rows[0], store.RecurringSerieses.PriceChangedOn).Get()
	if hasPrevious != hasChangedOn {
		t.Fatalf("previous amount present = %v but price change date present = %v", hasPrevious, hasChangedOn)
	}
	if !hasPrevious {
		return storedPriceChange{}
	}
	return storedPriceChange{previous: previous.String(), changedOn: changedOn.String(), present: true}
}

func TestReconcileRecordsThePriceChangeOnTheSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("spotify", "9.99", "2026-08-01", "2026-09-01", "2026-10-01")...)
	ledger.book(t, monthly("spotify", "10.99", "2026-11-01")...)
	ledger.reconcile(t)
	want := storedPriceChange{previous: "9.99", changedOn: "2026-11-01", present: true}
	if got := priceChangeOf(t, env, alice); got != want {
		t.Fatalf("price change after the newest payment at a new price = %+v, want 9.99 changed on 2026-11-01", got)
	}

	ledger.book(t, monthly("spotify", "10.99", "2026-12-01")...)
	ledger.reconcile(t)

	if got := priceChangeOf(t, env, alice); got != want {
		t.Fatalf("price change after the new price repeats = %+v, want 9.99 changed on 2026-11-01", got)
	}
}

func TestReconcileClearsAPriceChangeThatNoLongerExists(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("spotify", "9.99", "2026-09-01", "2026-10-01", "2026-11-01", "2026-12-01")...)
	ledger.reconcile(t)
	changedOn, _ := golem.ParseDate("2026-11-01")
	previous, _ := golem.ParseDecimal("8.99")
	_, err := env.System.RecurringSerieses.UpdateMany(context.Background(), golem.All[store.RecurringSeries](), store.RecurringSerieses.UpdateMany(
		store.RecurringSerieses.PreviousAmount.Set(previous), store.RecurringSerieses.PriceChangedOn.Set(changedOn)))
	if err != nil {
		t.Fatalf("seed a stale price change: %v", err)
	}

	ledger.reconcile(t)

	if got := priceChangeOf(t, env, alice); got.present {
		t.Fatalf("price change = %+v, want it cleared", got)
	}
}

func bookSubscriptionThatChangedPriceAmongUsage(t *testing.T, ledger *recurringLedger) (oldPrice, newPrice []golem.UUID) {
	t.Helper()
	oldPrice = ledger.book(t, monthly("spotify", "10.99", "2026-07-08", "2026-08-08")...)
	ledger.book(t, recurringEntry{payee: "spotify", date: "2026-08-20", amount: "2.50"})
	newPrice = ledger.book(t, monthly("spotify", "13.99", "2026-09-08", "2026-10-08")...)
	return oldPrice, newPrice
}

func requireFollowedThroughThePriceChange(t *testing.T, env *storetest.Env, owner storetest.TestUser, caller *store.Caller[store.Principal], moment string) {
	t.Helper()
	if got := markedSeriesOf(t, caller); got.amount != "13.99" || got.lastSeen != "2026-10-08" || got.occurrences != 4 {
		t.Fatalf("%s: marked = %+v, want the four payments at 13.99", moment, got)
	}
	if got := priceChangeOf(t, env, owner); got != (storedPriceChange{previous: "10.99", changedOn: "2026-09-08", present: true}) {
		t.Fatalf("%s: price change = %+v, want 10.99 changed on 2026-09-08", moment, got)
	}
}

func TestReMarkingAtTheNewPriceFollowsTheSameSeriesAcrossARefresh(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	oldPrice, newPrice := bookSubscriptionThatChangedPriceAmongUsage(t, ledger)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	markMonthly(t, caller, oldPrice[0])
	requireFollowedThroughThePriceChange(t, env, alice, caller, "first mark")
	first := markedSeriesOf(t, caller).id

	markMonthly(t, caller, newPrice[0])
	requireFollowedThroughThePriceChange(t, env, alice, caller, "after re-marking")
	if again := markedSeriesOf(t, caller).id; again != first {
		t.Fatalf("re-marking created row %v, want the marked row %v updated", again, first)
	}

	ledger.reconcile(t)
	requireFollowedThroughThePriceChange(t, env, alice, caller, "after a refresh")
}

func TestReMarkingReplacesAStalePriceChangeWithTheFollowedOne(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	_, newPrice := bookSubscriptionThatChangedPriceAmongUsage(t, ledger)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	ctx := context.Background()
	markMonthly(t, caller, newPrice[0])
	changedOn, _ := golem.ParseDate("2026-09-08")
	stale, _ := golem.ParseDecimal("2.50")
	if _, err := env.System.RecurringSerieses.UpdateMany(ctx, golem.All[store.RecurringSeries](), store.RecurringSerieses.UpdateMany(
		store.RecurringSerieses.PreviousAmount.Set(stale), store.RecurringSerieses.PriceChangedOn.Set(changedOn))); err != nil {
		t.Fatalf("seed a stale price change: %v", err)
	}

	markMonthly(t, caller, newPrice[1])
	requireFollowedThroughThePriceChange(t, env, alice, caller, "after re-marking")

	ledger.reconcile(t)
	requireFollowedThroughThePriceChange(t, env, alice, caller, "after a refresh")
}

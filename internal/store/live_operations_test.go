package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type openInvalidations func(context.Context, *store.Caller[store.Principal]) (golem.InvalidationStream, error)

func openLiveStream(t *testing.T, env *storetest.Env, user storetest.TestUser, open openInvalidations) golem.InvalidationStream {
	t.Helper()
	stream, err := open(context.Background(), env.Caller(t, user, store.ScopeRead))
	if err != nil {
		t.Fatalf("open invalidations for %s: %v", user.Username, err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

func recordBalance(t *testing.T, ledger *recurringLedger, amount string) {
	t.Helper()
	_, err := ledger.env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(ledger.owner.ID), store.Balances.AccountID.Create(ledger.account), store.Balances.BalanceType.Create("CLBD"),
		store.Balances.AsOf.Create(mustDate(t, "2026-11-20")), store.Balances.Amount.Create(mustDecimal(t, amount)), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(ledger.env.Clock.Now())))
	if err != nil {
		t.Fatalf("record balance: %v", err)
	}
}

func liveLedgers(t *testing.T, open openInvalidations) (alice, bob *recurringLedger, stream golem.InvalidationStream) {
	t.Helper()
	env := storetest.New(t)
	aliceUser := env.AddUser(t, "alice", store.RoleMember)
	alice = newRecurringLedger(t, env, aliceUser)
	bob = newRecurringLedger(t, env, env.AddUser(t, "bob", store.RoleMember))
	publishEvents(t, env)
	return alice, bob, openLiveStream(t, env, aliceUser, open)
}

func TestUpcomingBillsIsInvalidatedByANewSeries(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenUpcomingBillsInvalidations)

	alice.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	alice.reconcile(t)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("upcomingBills was not invalidated by a new recurring series")
	}
}

func TestUpcomingBillsIsInvalidatedByANewBalance(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenUpcomingBillsInvalidations)

	recordBalance(t, alice, "120.00")

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("upcomingBills was not invalidated by a new balance")
	}
}

func TestUpcomingBillsIgnoresAnotherUsersChanges(t *testing.T) {
	_, bob, stream := liveLedgers(t, store.OpenUpcomingBillsInvalidations)

	bob.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	bob.reconcile(t)
	recordBalance(t, bob, "120.00")

	if invalidatedWithin(stream, quietPeriod) {
		t.Fatal("upcomingBills was invalidated by another user's changes")
	}
}

func TestUpcomingBillsIsInvalidatedByAChangeToTheAccountsDisplayName(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenUpcomingBillsInvalidations)

	_, err := alice.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(alice.account),
		store.Accounts.Update(store.Accounts.Currency.Set("GBP")), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("change account currency: %v", err)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("upcomingBills was not invalidated by a change to the account's display name")
	}
}

func TestBalanceTrendIsInvalidatedByANewBalance(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenBalanceTrendInvalidations)

	recordBalance(t, alice, "120.00")

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("balanceTrend was not invalidated by a new balance")
	}
}

func TestBalanceTrendIsInvalidatedByAnAccountCurrencyChange(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenBalanceTrendInvalidations)

	_, err := alice.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(alice.account),
		store.Accounts.Update(store.Accounts.Currency.Set("USD")), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("change account currency: %v", err)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("balanceTrend was not invalidated by an account currency change")
	}
}

func TestBalanceTrendIgnoresAnotherUsersChanges(t *testing.T) {
	_, bob, stream := liveLedgers(t, store.OpenBalanceTrendInvalidations)

	recordBalance(t, bob, "120.00")

	if invalidatedWithin(stream, quietPeriod) {
		t.Fatal("balanceTrend was invalidated by another user's changes")
	}
}

func mustDate(t *testing.T, text string) golem.Date {
	t.Helper()
	date, err := golem.ParseDate(text)
	if err != nil {
		t.Fatalf("parse date %q: %v", text, err)
	}
	return date
}

func mustDecimal(t *testing.T, text string) golem.Decimal {
	t.Helper()
	value, err := golem.ParseDecimal(text)
	if err != nil {
		t.Fatalf("parse decimal %q: %v", text, err)
	}
	return value
}

func bookPurchase(t *testing.T, ledger *recurringLedger) {
	t.Helper()
	ledger.book(t, monthly("bakery", "4.20", "2026-11-12")...)
}

func expireSession(t *testing.T, ledger *recurringLedger) {
	t.Helper()
	_, err := ledger.env.System.BankSessions.UpdateMany(context.Background(),
		store.BankSessions.UserID.Eq(ledger.owner.ID), store.BankSessions.UpdateMany(store.BankSessions.Status.Set(store.SessionExpired)))
	if err != nil {
		t.Fatalf("expire session: %v", err)
	}
}

func TestMonthlyHistoryIsInvalidatedByABookedPurchase(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenMonthlyHistoryInvalidations)

	bookPurchase(t, alice)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("monthlyHistory was not invalidated by a booked purchase")
	}
}

func TestMonthlySummaryIsInvalidatedByABookedPurchase(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenMonthlySummaryInvalidations)

	bookPurchase(t, alice)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("monthlySummary was not invalidated by a booked purchase")
	}
}

func TestFlowTotalsIsInvalidatedByABookedPurchase(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenFlowTotalsInvalidations)

	bookPurchase(t, alice)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("flowTotals was not invalidated by a booked purchase")
	}
}

func TestHoldingsIsInvalidatedByANewBalance(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenHoldingsInvalidations)

	recordBalance(t, alice, "120.00")

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("holdings was not invalidated by a new balance")
	}
}

func TestAttentionIsInvalidatedByAnExpiredConnection(t *testing.T) {
	alice, _, stream := liveLedgers(t, store.OpenAttentionInvalidations)

	expireSession(t, alice)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("attention was not invalidated by an expired bank connection")
	}
}

func TestInsightsIgnoreAnotherUsersChanges(t *testing.T) {
	for name, open := range map[string]openInvalidations{
		"monthlyHistory": store.OpenMonthlyHistoryInvalidations,
		"monthlySummary": store.OpenMonthlySummaryInvalidations,
		"flowTotals":     store.OpenFlowTotalsInvalidations,
		"holdings":       store.OpenHoldingsInvalidations,
		"attention":      store.OpenAttentionInvalidations,
	} {
		t.Run(name, func(t *testing.T) {
			_, bob, stream := liveLedgers(t, open)

			bookPurchase(t, bob)
			recordBalance(t, bob, "120.00")
			expireSession(t, bob)

			if invalidatedWithin(stream, quietPeriod) {
				t.Fatalf("%s was invalidated by another user's changes", name)
			}
		})
	}
}

func renameAWatchedCategory(t *testing.T, open openInvalidations) golem.InvalidationStream {
	t.Helper()
	env := storetest.New(t)
	aliceUser := env.AddUser(t, "alice", store.RoleMember)
	newRecurringLedger(t, env, aliceUser)
	category, err := store.Mutate(context.Background(), env.Caller(t, aliceUser, store.ScopeReadWrite), store.CreateCategory, store.CreateCategoryArgs{Name: "Pantry", Color: store.ColorAsh})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	id, _ := golem.Value(category, store.Categories.ID).Get()
	publishEvents(t, env)
	stream := openLiveStream(t, env, aliceUser, open)
	if _, err := env.System.Categories.Update(context.Background(), store.Categories.ByID.Value(id), store.Categories.Update(store.Categories.Name.Set("Groceries"))); err != nil {
		t.Fatalf("rename category: %v", err)
	}
	return stream
}

func TestMonthlySummaryIsInvalidatedByARenamedCategory(t *testing.T) {
	stream := renameAWatchedCategory(t, store.OpenMonthlySummaryInvalidations)

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("monthlySummary was not invalidated by renaming a category its breakdown names")
	}
}

func TestMonthlyHistoryIsNotInvalidatedByARenamedCategory(t *testing.T) {
	stream := renameAWatchedCategory(t, store.OpenMonthlyHistoryInvalidations)

	if invalidatedWithin(stream, quietPeriod) {
		t.Fatal("monthlyHistory, which names no category, was invalidated by a category rename")
	}
}

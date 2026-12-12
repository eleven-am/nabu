package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func historyOf(t *testing.T, env *storetest.Env, user storetest.TestUser, months golem.InputValue[int32]) []store.MonthlyTotalsResult {
	t.Helper()
	history, err := store.MonthlyHistory(context.Background(), env.Caller(t, user, store.ScopeRead), store.MonthlyHistoryArgs{Months: months})
	if err != nil {
		t.Fatalf("monthly history: %v", err)
	}
	return history
}

func TestMonthlyHistoryListsTheCurrentMonthFirstAndTwelveMonthsByDefault(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	alice := ledger.owner
	for _, p := range []payment{
		{payee: "Aardvark", date: "2026-12-02", amount: "10.00"},
		{payee: "Bakery", date: "2026-01-31", amount: "4.00"},
		{payee: "Cobbler", date: "2025-12-31", amount: "999.00"},
	} {
		ledger.pay(t, p)
	}
	ledger.regroup(t)

	history := historyOf(t, env, alice, golem.InputValue[int32]{})

	if len(history) != 12 {
		t.Fatalf("history has %d months, want 12", len(history))
	}
	if history[0].Year != 2026 || history[0].Month != 12 || history[11].Year != 2026 || history[11].Month != 1 {
		t.Fatalf("history runs %d-%d to %d-%d, want 2026-12 down to 2026-01", history[0].Year, history[0].Month, history[11].Year, history[11].Month)
	}
	if rows := insightsRows(history[0].Entries); len(rows) != 1 || rows[0].total != insightsDecimal(t, "10.00") {
		t.Fatalf("current month rows = %+v", rows)
	}
	if rows := insightsRows(history[11].Entries); len(rows) != 1 || rows[0].total != insightsDecimal(t, "4.00") {
		t.Fatalf("oldest month rows = %+v", rows)
	}
}

func TestMonthlyHistoryCrossesYearBoundariesAndHonoursTheRequestedCount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	history := historyOf(t, env, alice, golem.InputValueOf[int32](24))

	if len(history) != 24 || history[0].Month != 12 || history[1].Month != 11 || history[12].Year != 2025 || history[12].Month != 12 || history[23].Year != 2025 || history[23].Month != 1 {
		t.Fatalf("history months = %d..%d, want 24 consecutive months down to 2025-01", history[0].Month, history[23].Month)
	}
	if got := len(historyOf(t, env, alice, golem.InputValueOf[int32](2))); got != 2 {
		t.Fatalf("history of 2 months has %d entries", got)
	}
}

func TestMonthlyHistoryRefusesAMonthCountOutsideOneToTwentyFour(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	for _, months := range []int32{0, -1, 25, 1000} {
		_, err := store.MonthlyHistory(context.Background(), env.Caller(t, alice, store.ScopeRead), store.MonthlyHistoryArgs{Months: golem.InputValueOf(months)})
		if failure := insightsErrorOf(t, err); failure.Code != golem.CodeBadUserInput || failure.Reason != "INVALID_PERIOD" {
			t.Fatalf("months %d failed with %s/%s, want BAD_USER_INPUT/INVALID_PERIOD", months, failure.Code, failure.Reason)
		}
	}
}

func TestMonthlyHistoryFollowsTheClockIntoTheNextMonth(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	env.Clock.Advance(40 * 24 * time.Hour)

	history := historyOf(t, env, alice, golem.InputValueOf[int32](1))

	if history[0].Year != 2027 || history[0].Month != 1 {
		t.Fatalf("current month = %d-%d, want 2027-01", history[0].Year, history[0].Month)
	}
}

func TestMonthlySummaryBreaksSpendingDownByCurrencyAndCategoryWithUncategorisedAsNull(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	for _, p := range []payment{
		{payee: "Market", date: "2026-12-01", amount: "10.10"},
		{payee: "Market", date: "2026-12-02", amount: "0.20"},
		{payee: "Bistrot", date: "2026-12-03", amount: "3.00"},
		{payee: "Market", date: "2026-12-04", amount: "5.00", currency: "USD"},
		{payee: "Mystery", date: "2026-12-05", amount: "7.00"},
		{payee: "Fondation", date: "2026-12-06", amount: "900.00", direction: store.DirectionCredit},
		{payee: "Market", date: "2026-11-30", amount: "500.00"},
	} {
		ledger.pay(t, p)
	}
	ledger.regroup(t)
	groceries := ledger.createCategory(t, "Pantry")
	dining := ledger.createCategory(t, "Supper")
	for payeeKey, category := range map[string]golem.UUID{"market": groceries, "bistrot": dining} {
		if err := ledger.assignPayee(t, payeeKey, category); err != nil {
			t.Fatal(err)
		}
	}

	summary := ledger.monthlySummary(t, 2026, 12)

	type total struct {
		currency string
		category golem.UUID
		none     bool
		amount   string
		count    int32
	}
	var got []total
	for _, entry := range summary.Categories {
		line := total{currency: entry.Currency, none: entry.Category == nil, amount: entry.Total.String(), count: entry.Count}
		if entry.Category != nil {
			line.category, _ = golem.Value(*entry.Category, store.Categories.ID).Get()
		}
		got = append(got, line)
	}
	if len(got) != 4 {
		t.Fatalf("category totals = %+v, want 4 groups", got)
	}
	want := map[total]bool{
		{currency: "EUR", category: groceries, amount: insightsDecimal(t, "10.30"), count: 2}: true,
		{currency: "EUR", category: dining, amount: insightsDecimal(t, "3.00"), count: 1}:     true,
		{currency: "EUR", none: true, amount: insightsDecimal(t, "7.00"), count: 1}:           true,
		{currency: "USD", category: groceries, amount: insightsDecimal(t, "5.00"), count: 1}:  true,
	}
	for _, line := range got {
		if !want[line] {
			t.Fatalf("unexpected category total %+v in %+v", line, got)
		}
	}
}

func TestMonthlyHistoryNeverIncludesAnotherUsersSpending(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alice.pay(t, payment{payee: "Shop", date: "2026-12-01", amount: "1.00"})
	alice.regroup(t)
	bob.pay(t, payment{payee: "Shop", date: "2026-12-01", amount: "800.00"})
	bob.regroup(t)
	if err := bob.assignPayee(t, "shop", bob.createCategory(t, "Bobs")); err != nil {
		t.Fatal(err)
	}

	history := historyOf(t, env, alice.owner, golem.InputValueOf[int32](1))

	if rows := insightsRows(history[0].Entries); len(rows) != 1 || rows[0].total != insightsDecimal(t, "1.00") {
		t.Fatalf("alice's month = %+v", rows)
	}
}

func activityStartOf(t *testing.T, env *storetest.Env, user storetest.TestUser) store.ActivityStart {
	t.Helper()
	start, err := store.ViewActivityStart(context.Background(), env.Caller(t, user, store.ScopeRead), store.ActivityStartArgs{})
	if err != nil {
		t.Fatalf("activity start: %v", err)
	}
	return start
}

func TestActivityStartIsTheMonthOfTheEarliestCountedPaymentBeyondTheHistoryWindow(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	if start := activityStartOf(t, env, ledger.owner); start.Month != nil {
		t.Fatalf("activity start without payments = %v, want none", start.Month)
	}
	for _, p := range []payment{
		{payee: "Aardvark", date: "2026-12-02", amount: "10.00"},
		{payee: "Bakery", date: "2023-03-15", amount: "4.00"},
		{payee: "Fondation", date: "2024-07-01", amount: "900.00", direction: store.DirectionCredit},
	} {
		ledger.pay(t, p)
	}
	ledger.regroup(t)

	start := activityStartOf(t, env, ledger.owner)

	if start.Month == nil || start.Month.String() != "2023-03-01" {
		t.Fatalf("activity start = %v, want 2023-03-01", start.Month)
	}
	if other := activityStartOf(t, env, env.AddUser(t, "bob", store.RoleMember)); other.Month != nil {
		t.Fatalf("another user's activity start = %v, want none", other.Month)
	}
}

func TestCategoryTotalsAddUpSpendingByCategoryOverAnyRange(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	for _, p := range []payment{
		{payee: "Market", date: "2023-03-15", amount: "4.00"},
		{payee: "Market", date: "2026-12-02", amount: "10.00"},
		{payee: "Mystery", date: "2025-06-01", amount: "7.00"},
		{payee: "Market", date: "2026-12-03", amount: "99.00", currency: "USD"},
	} {
		ledger.pay(t, p)
	}
	ledger.regroup(t)
	groceries := ledger.createCategory(t, "Pantry")
	if err := ledger.assignPayee(t, "market", groceries); err != nil {
		t.Fatal(err)
	}
	from, _ := golem.NewDate(2023, time.March, 1)
	to, _ := golem.NewDate(2026, time.December, 9)

	totals, err := store.CategoryTotals(context.Background(), env.Caller(t, ledger.owner, store.ScopeRead), store.CategoryTotalsArgs{Currency: "EUR", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, total := range totals.Categories {
		key := "none"
		if total.Category != nil {
			id, _ := golem.Value(*total.Category, store.Categories.ID).Get()
			if id == groceries {
				key = "groceries"
			}
		}
		got[key] = total.Total.String()
	}
	want := map[string]string{"groceries": insightsDecimal(t, "14.00"), "none": insightsDecimal(t, "7.00")}
	if len(got) != len(want) || got["groceries"] != want["groceries"] || got["none"] != want["none"] {
		t.Fatalf("category totals = %v, want %v", got, want)
	}
}

func TestCategoryTotalsListTheLargestFirstWithTheShareThatIsCategorised(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	for _, p := range []payment{
		{payee: "Mystery", date: "2026-12-01", amount: "7.00"},
		{payee: "Market", date: "2026-12-02", amount: "14.00"},
	} {
		ledger.pay(t, p)
	}
	ledger.regroup(t)
	pantry := ledger.createCategory(t, "Pantry")
	if err := ledger.assignPayee(t, "market", pantry); err != nil {
		t.Fatal(err)
	}
	from, _ := golem.NewDate(2026, time.December, 1)
	to, _ := golem.NewDate(2026, time.December, 9)

	spending, err := store.CategoryTotals(context.Background(), env.Caller(t, ledger.owner, store.ScopeRead), store.CategoryTotalsArgs{Currency: "EUR", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}

	if len(spending.Categories) != 2 || spending.Categories[0].Category == nil || spending.Categories[1].Category != nil {
		t.Fatalf("categories = %+v, want Pantry (14) before uncategorised (7)", spending.Categories)
	}
	if spending.Coverage == nil || *spending.Coverage != 66 {
		t.Fatalf("coverage = %v, want 66 percent of spending categorised", spending.Coverage)
	}
}

func TestCategoryTotalsHaveNoCoverageWithoutSpending(t *testing.T) {
	env := storetest.New(t)
	ledger := newCategoryFixture(t, env, "alice")
	from, _ := golem.NewDate(2026, time.December, 1)
	to, _ := golem.NewDate(2026, time.December, 9)

	spending, err := store.CategoryTotals(context.Background(), env.Caller(t, ledger.owner, store.ScopeRead), store.CategoryTotalsArgs{Currency: "EUR", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}

	if len(spending.Categories) != 0 || spending.Coverage != nil {
		t.Fatalf("spending = %+v, want no categories and an unknown coverage", spending)
	}
}

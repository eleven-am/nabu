package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func trendArgs(t *testing.T, from, to string, step store.FlowBucket) store.BalanceTrendArgs {
	t.Helper()
	first, err := golem.ParseDate(from)
	if err != nil {
		t.Fatal(err)
	}
	last, err := golem.ParseDate(to)
	if err != nil {
		t.Fatal(err)
	}
	return store.BalanceTrendArgs{From: first, To: last, Step: step}
}

func trendsFor(t *testing.T, env *storetest.Env, user storetest.TestUser, args store.BalanceTrendArgs) []store.CurrencyBalanceTrend {
	t.Helper()
	trends, err := store.BalanceTrend(context.Background(), env.Caller(t, user, store.ScopeRead), args)
	if err != nil {
		t.Fatalf("balance trend: %v", err)
	}
	return trends
}

func trendOf(t *testing.T, env *storetest.Env, user storetest.TestUser, from, to string, step store.FlowBucket) map[string]map[string]string {
	t.Helper()
	byCurrency := make(map[string]map[string]string)
	for _, trend := range trendsFor(t, env, user, trendArgs(t, from, to, step)) {
		totals := make(map[string]string, len(trend.Points))
		for _, point := range trend.Points {
			totals[point.Date.String()] = point.Total.String()
		}
		byCurrency[trend.Currency] = totals
	}
	return byCurrency
}

func requireTotals(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("trend = %v, want %v", got, want)
	}
	for date, total := range want {
		if got[date] != total {
			t.Fatalf("trend = %v, want %v", got, want)
		}
	}
}

func TestBalanceTrendCarriesTheLastKnownBalanceAcrossAGap(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-11-30", "100.00", "EUR")
	book.balance(t, account, "CLBD", "2026-12-03", "130.00", "EUR")

	totals := trendOf(t, env, alice, "2026-11-30", "2026-12-04", store.FlowBucketDay)["EUR"]

	want := map[string]string{"2026-11-30": "100", "2026-12-01": "100", "2026-12-02": "100", "2026-12-03": "130", "2026-12-04": "130"}
	for day, total := range want {
		if totals[day] != total {
			t.Fatalf("trend = %v, want %v (last known balance carried across the gap)", totals, want)
		}
	}
}

func TestBalanceTrendUsesThePreferredBookedBalanceOfEachDay(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-12-04", "90.00", "EUR")
	book.balance(t, account, "ITBD", "2026-12-04", "95.00", "EUR")

	totals := trendOf(t, env, alice, "2026-12-04", "2026-12-04", store.FlowBucketDay)["EUR"]

	if totals["2026-12-04"] != "95" {
		t.Fatalf("trend = %v, want the interim booked 95 for 2026-12-04", totals)
	}
}

func TestBalanceTrendIgnoresBalanceTypesThatAreNotRealBalances(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	counted := book.account(t, "real", "EUR")
	informational := book.account(t, "informational", "EUR")
	book.balance(t, counted, "CLBD", "2026-12-04", "100.00", "EUR")
	book.balance(t, counted, "INFO", "2026-12-04", "999.00", "EUR")
	book.balance(t, informational, "XPCD", "2026-12-04", "500.00", "EUR")
	book.balance(t, informational, "OTHR", "2026-12-03", "400.00", "EUR")

	totals := trendOf(t, env, alice, "2026-12-03", "2026-12-04", store.FlowBucketDay)["EUR"]

	if len(totals) != 1 || totals["2026-12-04"] != "100" {
		t.Fatalf("trend = %v, want only the real 100 and nothing from XPCD, OTHR or INFO", totals)
	}
}

func TestBalanceTrendCountsAnAccountOnlyFromItsFirstKnownDay(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	existing := book.account(t, "existing", "EUR")
	opened := book.account(t, "opened", "EUR")
	book.balance(t, existing, "CLBD", "2026-12-01", "100.00", "EUR")
	book.balance(t, opened, "CLBD", "2026-12-03", "500.00", "EUR")

	totals := trendOf(t, env, alice, "2026-12-01", "2026-12-04", store.FlowBucketDay)["EUR"]

	if totals["2026-12-02"] != "100" || totals["2026-12-03"] != "600" || totals["2026-12-04"] != "600" {
		t.Fatalf("trend = %v, want 100 before the second account opens and 600 after", totals)
	}
}

func TestBalanceTrendKeepsCurrenciesApartAndSkipsOtherPeoplesAccounts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	bobBook := newHoldingsBook(t, env, bob)
	euros := book.account(t, "euros", "EUR")
	dollars := book.account(t, "dollars", "USD")
	foreign := bobBook.account(t, "foreign", "EUR")
	book.balance(t, euros, "CLBD", "2026-12-04", "100.00", "EUR")
	book.balance(t, dollars, "CLBD", "2026-12-04", "7.00", "USD")
	bobBook.balance(t, foreign, "CLBD", "2026-12-04", "1000.00", "EUR")

	trends := trendOf(t, env, alice, "2026-12-04", "2026-12-04", store.FlowBucketDay)

	if len(trends) != 2 || trends["EUR"]["2026-12-04"] != "100" || trends["USD"]["2026-12-04"] != "7" {
		t.Fatalf("trends = %v, want EUR 100 and USD 7 apart, without bob's balance", trends)
	}
}

func TestBalanceTrendStepsDailyAcrossAMonthCarryingBalancesForward(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-11-28", "100.00", "EUR")
	book.balance(t, account, "CLBD", "2026-12-03", "130.00", "EUR")

	totals := trendOf(t, env, alice, "2026-12-01", "2026-12-04", store.FlowBucketDay)["EUR"]

	requireTotals(t, totals, map[string]string{"2026-12-01": "100", "2026-12-02": "100", "2026-12-03": "130", "2026-12-04": "130"})
}

func TestBalanceTrendStepsWeeklyWithTheBalanceAtTheEndOfEachWeek(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-01-01", "100.00", "EUR")
	book.balance(t, account, "CLBD", "2026-01-07", "110.00", "EUR")
	book.balance(t, account, "CLBD", "2026-01-08", "120.00", "EUR")
	book.balance(t, account, "CLBD", "2026-01-14", "130.00", "EUR")

	totals := trendOf(t, env, alice, "2026-01-01", "2026-01-17", store.FlowBucketWeek)["EUR"]

	requireTotals(t, totals, map[string]string{"2026-01-01": "110", "2026-01-08": "130", "2026-01-15": "130"})
}

func TestBalanceTrendStepsMonthlyWithTheBalanceAtTheEndOfEachMonthAndOfTheRange(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-01-15", "100.00", "EUR")
	book.balance(t, account, "CLBD", "2026-02-10", "150.00", "EUR")
	book.balance(t, account, "CLBD", "2026-03-02", "170.00", "EUR")

	totals := trendOf(t, env, alice, "2026-01-01", "2026-03-10", store.FlowBucketMonth)["EUR"]

	requireTotals(t, totals, map[string]string{"2026-01-01": "100", "2026-02-01": "150", "2026-03-01": "170"})
}

func TestBalanceTrendOmitsStepsBeforeTheFirstKnownBalance(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-02-10", "150.00", "EUR")

	totals := trendOf(t, env, alice, "2026-01-01", "2026-03-10", store.FlowBucketMonth)["EUR"]

	requireTotals(t, totals, map[string]string{"2026-02-01": "150", "2026-03-01": "150"})
}

func TestBalanceTrendIsEmptyForARangeWithoutAnyBalance(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	trends := trendsFor(t, env, alice, trendArgs(t, "2026-01-01", "2026-03-10", store.FlowBucketWeek))

	if len(trends) != 0 {
		t.Fatalf("trends = %v, want none", trends)
	}
}

func TestBalanceTrendRefusesARangeThatEndsBeforeItStarts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	_, err := store.BalanceTrend(context.Background(), env.Caller(t, alice, store.ScopeRead), trendArgs(t, "2026-03-10", "2026-03-09", store.FlowBucketDay))

	if failure := insightsErrorOf(t, err); failure.Code != golem.CodeBadUserInput || failure.Reason != "INVALID_PERIOD" {
		t.Fatalf("failed with %s/%s, want BAD_USER_INPUT/INVALID_PERIOD", failure.Code, failure.Reason)
	}
}

func TestBalanceTrendRefusesAStepThatIsNotDayWeekOrMonth(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	_, err := store.BalanceTrend(context.Background(), env.Caller(t, alice, store.ScopeRead), trendArgs(t, "2026-03-01", "2026-03-09", store.FlowBucketNone))

	if failure := insightsErrorOf(t, err); failure.Code != golem.CodeBadUserInput || failure.Reason != "INVALID_PERIOD" {
		t.Fatalf("failed with %s/%s, want BAD_USER_INPUT/INVALID_PERIOD", failure.Code, failure.Reason)
	}
}

func TestBalanceTrendRefusesMoreThanFourHundredPoints(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	cases := []struct {
		from, to string
		step     store.FlowBucket
	}{
		{"2025-01-01", "2026-03-01", store.FlowBucketDay},
		{"2018-01-01", "2026-03-01", store.FlowBucketWeek},
		{"1990-01-01", "2026-03-01", store.FlowBucketMonth},
	}
	for _, c := range cases {
		_, err := store.BalanceTrend(context.Background(), env.Caller(t, alice, store.ScopeRead), trendArgs(t, c.from, c.to, c.step))
		if failure := insightsErrorOf(t, err); failure.Code != golem.CodeBadUserInput || failure.Reason != "INVALID_PERIOD" {
			t.Fatalf("%s %s..%s failed with %s/%s, want BAD_USER_INPUT/INVALID_PERIOD", c.step, c.from, c.to, failure.Code, failure.Reason)
		}
	}
}

func TestBalanceTrendAcceptsExactlyFourHundredPoints(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2025-01-01", "10.00", "EUR")

	totals := trendOf(t, env, alice, "2025-01-01", "2026-02-04", store.FlowBucketDay)["EUR"]

	if len(totals) != 400 {
		t.Fatalf("trend has %d points, want 400", len(totals))
	}
}

func TestBalanceTrendReturnsAtMostTwelveCurrencies(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	for _, currency := range []string{"AUD", "BRL", "CAD", "CHF", "CZK", "DKK", "EUR", "GBP", "HUF", "JPY", "NOK", "NZD", "PLN", "SEK"} {
		account := book.account(t, currency, currency)
		book.balance(t, account, "CLBD", "2026-12-04", "1.00", currency)
	}

	trends := trendOf(t, env, alice, "2026-12-04", "2026-12-04", store.FlowBucketDay)

	if len(trends) != 12 {
		t.Fatalf("trend has %d currencies, want 12", len(trends))
	}
}

func TestBalanceTrendOfOneAccountReadsOnlyThatAccount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	current := book.account(t, "current", "EUR")
	savings := book.account(t, "savings", "EUR")
	bobs := newHoldingsBook(t, env, bob).account(t, "bobs", "EUR")
	book.balance(t, current, "CLBD", "2026-12-04", "100.00", "EUR")
	book.balance(t, savings, "CLBD", "2026-12-04", "900.00", "EUR")

	args := trendArgs(t, "2026-12-04", "2026-12-04", store.FlowBucketDay)
	args.Account = golem.InputValueOf(current)
	onlyCurrent := trendsFor(t, env, alice, args)
	args.Account = golem.InputValueOf(bobs)
	someoneElses := trendsFor(t, env, alice, args)

	if len(onlyCurrent) != 1 || len(onlyCurrent[0].Points) != 1 || onlyCurrent[0].Points[0].Total.String() != "100" {
		t.Fatalf("trend of the current account = %+v, want EUR 100 without the savings balance", onlyCurrent)
	}
	if len(someoneElses) != 0 {
		t.Fatalf("trend of another user's account = %+v, want nothing", someoneElses)
	}
}

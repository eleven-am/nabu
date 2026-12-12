package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func loadHistories(t *testing.T, accounts ...golem.UUID) map[golem.UUID][]golem.Row[store.Balance] {
	t.Helper()
	histories, err := store.LoadAccountBalanceHistories(context.Background(), accounts, store.AccountBalanceArgs{})
	if err != nil {
		t.Fatalf("load balance histories: %v", err)
	}
	return histories
}

func asOfDates(t *testing.T, rows []golem.Row[store.Balance]) []string {
	t.Helper()
	dates := make([]string, 0, len(rows))
	for _, row := range rows {
		date, ok := golem.Value(row, store.Balances.AsOf).Get()
		if !ok {
			t.Fatal("history row does not carry asOf")
		}
		dates = append(dates, date.String())
	}
	return dates
}

func TestBalanceHistoryHoldsOnePreferredBalancePerDayOldestFirstWithinNinetyDays(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-12-03", "90.00", "EUR")
	book.balance(t, account, "ITBD", "2026-12-03", "95.00", "EUR")
	book.balance(t, account, "CLBD", "2026-12-01", "80.00", "EUR")
	book.balance(t, account, "XPCD", "2026-12-04", "70.00", "EUR")
	book.balance(t, account, "CLBD", "2026-09-05", "10.00", "EUR")
	book.balance(t, account, "CLBD", "2026-09-06", "20.00", "EUR")

	history := loadHistories(t, account)[account]

	if got := strings.Join(asOfDates(t, history), ","); got != "2026-09-06,2026-12-01,2026-12-03,2026-12-04" {
		t.Fatalf("history days = %s, want 2026-09-06,2026-12-01,2026-12-03,2026-12-04 (ninety days, one preferred balance per day, oldest first)", got)
	}
	preferred, _ := golem.Value(history[2], store.Balances.Amount).Get()
	if preferred.String() != "95" {
		t.Fatalf("2026-12-03 amount = %s, want the interim booked 95", preferred)
	}
}

func TestBalanceHistoryBatchesEveryRequestedAccountUnderItsOwnKey(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	checking := book.account(t, "checking", "EUR")
	savings := book.account(t, "savings", "EUR")
	idle := book.account(t, "idle", "EUR")
	book.balance(t, checking, "CLBD", "2026-12-04", "10.00", "EUR")
	book.balance(t, savings, "CLBD", "2026-12-04", "500.00", "EUR")

	histories := loadHistories(t, checking, savings, idle)

	amountOf := func(account golem.UUID) string {
		amount, _ := golem.Value(histories[account][0], store.Balances.Amount).Get()
		return amount.String()
	}
	if amountOf(checking) != "10" || amountOf(savings) != "500" {
		t.Fatalf("checking=%s savings=%s, want each account under its own key", amountOf(checking), amountOf(savings))
	}
	if history, present := histories[idle]; !present || len(history) != 0 {
		t.Fatalf("idle account history = %v (present=%v), want an empty list", history, present)
	}
}

func TestBalanceHistoryRanksOnlyBalancesInTheAccountsCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-12-04", "70.00", "EUR")
	book.balance(t, account, "ITBD", "2026-12-04", "900.00", "USD")

	history := loadHistories(t, account)[account]

	if len(history) != 1 {
		t.Fatalf("history has %d rows, want one EUR balance", len(history))
	}
	amount, _ := golem.Value(history[0], store.Balances.Amount).Get()
	if amount.String() != "70" {
		t.Fatalf("history amount = %s, want the matching EUR balance", amount)
	}
}

func TestBalanceHistoryOfAccountsOfDifferentOwnersStaysWithEachOwner(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceBook := newHoldingsBook(t, env, alice)
	bobBook := newHoldingsBook(t, env, bob)
	aliceAccount := aliceBook.account(t, "a", "EUR")
	bobAccount := bobBook.account(t, "b", "EUR")
	aliceBook.balance(t, aliceAccount, "CLBD", "2026-12-04", "10.00", "EUR")
	bobBook.balance(t, bobAccount, "CLBD", "2026-12-04", "5000.00", "EUR")
	bobBook.balance(t, aliceAccount, "CLBD", "2026-12-03", "7777.00", "EUR")

	histories := loadHistories(t, aliceAccount, bobAccount)

	if got := strings.Join(asOfDates(t, histories[aliceAccount]), ","); got != "2026-12-04" {
		t.Fatalf("alice's account history days = %s, want only the row owned by alice", got)
	}
	amount, _ := golem.Value(histories[bobAccount][0], store.Balances.Amount).Get()
	if len(histories[bobAccount]) != 1 || amount.String() != "5000" {
		t.Fatalf("bob's account history = %v, want only bob's 5000", histories[bobAccount])
	}
}

func TestAccountBalanceHistoryResolvesOverGraphQLForTheSignedInUser(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceBook := newHoldingsBook(t, env, alice)
	bobBook := newHoldingsBook(t, env, bob)
	aliceBook.balance(t, aliceBook.account(t, "a", "EUR"), "CLBD", "2026-12-04", "10.00", "EUR")
	bobBook.balance(t, bobBook.account(t, "b", "EUR"), "CLBD", "2026-12-04", "5000.00", "EUR")

	response := recurringGraphQL(t, env, alice, `{ accounts(take: 5) { name balanceHistory { asOf amount } } }`)

	if !strings.Contains(response, `"amount":"10"`) || strings.Contains(response, "5000.00") {
		t.Fatalf("response = %s, want only alice's balance history", response)
	}
}

func TestBalanceTraceSamplesTheHistoryKeepingItsFirstAndLatestDays(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	first := time.Date(2026, time.October, 26, 0, 0, 0, 0, time.UTC)
	for day := range 40 {
		book.balance(t, account, "CLBD", first.AddDate(0, 0, day).Format(time.DateOnly), fmt.Sprintf("%d.00", day), "EUR")
	}

	response := recurringGraphQL(t, env, alice, `{ accounts(take: 5) { balanceTrace { asOf } balanceHistory { asOf } } }`)

	var decoded struct {
		Data struct {
			Accounts []struct {
				BalanceTrace   []struct{ AsOf string } `json:"balanceTrace"`
				BalanceHistory []struct{ AsOf string } `json:"balanceHistory"`
			} `json:"accounts"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(response), &decoded); err != nil || len(decoded.Data.Accounts) != 1 {
		t.Fatalf("response = %s", response)
	}
	listed := decoded.Data.Accounts[0]
	if len(listed.BalanceHistory) != 40 {
		t.Fatalf("history has %d days, want all 40", len(listed.BalanceHistory))
	}
	trace := listed.BalanceTrace
	if len(trace) != 16 || trace[0].AsOf != "2026-10-26" || trace[15].AsOf != "2026-12-04" {
		t.Fatalf("trace = %v, want 16 points from 2026-10-26 to 2026-12-04", trace)
	}
	for i := 1; i < len(trace); i++ {
		if trace[i].AsOf <= trace[i-1].AsOf {
			t.Fatalf("trace = %v, want strictly ascending days", trace)
		}
	}
}

func TestBalanceTraceOfAShortHistoryIsTheWholeHistory(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-12-03", "90.00", "EUR")
	book.balance(t, account, "CLBD", "2026-12-04", "95.00", "EUR")

	traces, err := store.LoadAccountBalanceTraces(context.Background(), []golem.UUID{account}, store.AccountBalanceArgs{})
	if err != nil {
		t.Fatalf("load balance traces: %v", err)
	}
	if got := strings.Join(asOfDates(t, traces[account]), ","); got != "2026-12-03,2026-12-04" {
		t.Fatalf("trace days = %s, want the whole short history", got)
	}
}

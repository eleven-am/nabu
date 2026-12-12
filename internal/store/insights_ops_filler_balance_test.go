package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func loadFillerBalances(t *testing.T, accounts ...golem.UUID) map[golem.UUID]bool {
	t.Helper()
	filler, err := store.LoadAccountBalanceIsFiller(context.Background(), accounts, store.AccountBalanceArgs{})
	if err != nil {
		t.Fatalf("load filler balances: %v", err)
	}
	return filler
}

func TestBalanceIsFillerOnlyWhenTheBankSendsNothingButZeroOTHR(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	card := book.account(t, "card", "EUR")
	usd := book.account(t, "usd", "USD")
	mixed := book.account(t, "mixed", "EUR")
	fresh := book.account(t, "fresh", "EUR")
	book.balance(t, card, "OTHR", "2026-12-03", "0.000", "EUR")
	book.balance(t, card, "OTHR", "2026-12-04", "0.000", "EUR")
	book.balance(t, usd, "ITAV", "2026-12-04", "0", "USD")
	book.balance(t, mixed, "OTHR", "2026-12-03", "0.000", "EUR")
	book.balance(t, mixed, "CLBD", "2026-12-04", "42.10", "EUR")

	filler := loadFillerBalances(t, card, usd, mixed, fresh)

	want := map[golem.UUID]bool{card: true, usd: false, mixed: false, fresh: false}
	for account, expected := range want {
		if got, present := filler[account]; !present || got != expected {
			t.Fatalf("account %s balanceIsFiller = %v (present=%v), want %v", account, got, present, expected)
		}
	}
}

func TestBalanceIsFillerIgnoresAnotherOwnersRowsOnTheAccount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceBook := newHoldingsBook(t, env, alice)
	bobBook := newHoldingsBook(t, env, bob)
	card := aliceBook.account(t, "card", "EUR")
	aliceBook.balance(t, card, "OTHR", "2026-12-04", "0.000", "EUR")
	bobBook.balance(t, card, "CLBD", "2026-12-04", "7777.00", "EUR")

	if !loadFillerBalances(t, card)[card] {
		t.Fatal("balanceIsFiller = false, want true: only alice's rows describe her account")
	}
}

func TestBalanceIsFillerReadsOnlyBalancesInTheAccountsCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	card := book.account(t, "card", "EUR")
	book.balance(t, card, "OTHR", "2026-12-04", "0.000", "EUR")
	book.balance(t, card, "CLBD", "2026-12-04", "310.00", "USD")

	if !loadFillerBalances(t, card)[card] {
		t.Fatal("balanceIsFiller = false, want true: the USD row is not a balance of the EUR account")
	}
}

func TestHoldingsCountAFillerOnlyAccountAsWithoutBalance(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	checking := book.account(t, "checking", "EUR")
	card := book.account(t, "card", "EUR")
	book.balance(t, checking, "CLBD", "2026-12-04", "80.00", "EUR")
	book.balance(t, card, "OTHR", "2026-11-20", "0.000", "EUR")

	eur := holdingsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "80" || eur.Accounts != 2 || eur.AccountsWithoutBalance != 1 {
		t.Fatalf("EUR holding = %+v, want 80 over 2 accounts with the card reported without a balance", eur)
	}
	if eur.OldestAsOf == nil || eur.OldestAsOf.String() != "2026-12-04" {
		t.Fatalf("EUR oldestAsOf = %v, want 2026-12-04, untouched by the card's filler", eur.OldestAsOf)
	}
}

func TestAccountBalanceIsFillerResolvesOverGraphQL(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	book.balance(t, book.account(t, "card", "EUR"), "OTHR", "2026-12-04", "0.000", "EUR")

	response := recurringGraphQL(t, env, alice, `{ accounts(take: 5) { name balanceIsFiller } }`)

	if !strings.Contains(response, `"balanceIsFiller":true`) {
		t.Fatalf("response = %s, want the card's balance reported as filler", response)
	}
}

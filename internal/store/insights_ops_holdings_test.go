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

type holdingsBook struct {
	env     *storetest.Env
	owner   storetest.TestUser
	session golem.UUID
}

func newHoldingsBook(t *testing.T, env *storetest.Env, owner storetest.TestUser) holdingsBook {
	t.Helper()
	session, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("book-"+owner.Username),
		store.BankSessions.AspspName.Create("Bank"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(30*24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	id, _ := golem.Value(session, store.BankSessions.ID).Get()
	return holdingsBook{env: env, owner: owner, session: id}
}

func (b holdingsBook) account(t *testing.T, name, currency string) golem.UUID {
	t.Helper()
	row, err := b.env.System.Accounts.Create(context.Background(), store.Accounts.Create(
		store.Accounts.UserID.Create(b.owner.ID), store.Accounts.BankSessionID.Create(b.session),
		store.Accounts.AccountKey.Create("key-"+name), store.Accounts.ExternalID.Create("ext-"+b.owner.Username+"-"+name),
		store.Accounts.IBAN.Create("FR76"+name), store.Accounts.Name.Create(name),
		store.Accounts.Currency.Create(currency), store.Accounts.AccountType.Create("CACC")), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account %s: %v", name, err)
	}
	id, _ := golem.Value(row, store.Accounts.ID).Get()
	return id
}

func (b holdingsBook) balance(t *testing.T, account golem.UUID, balanceType, asOf, amount, currency string) golem.UUID {
	t.Helper()
	date, err := golem.ParseDate(asOf)
	if err != nil {
		t.Fatalf("parse %q: %v", asOf, err)
	}
	value, err := golem.ParseDecimal(amount)
	if err != nil {
		t.Fatalf("parse %q: %v", amount, err)
	}
	row, err := b.env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(b.owner.ID), store.Balances.AccountID.Create(account), store.Balances.BalanceType.Create(balanceType),
		store.Balances.AsOf.Create(date), store.Balances.Amount.Create(value), store.Balances.Currency.Create(currency),
		store.Balances.FetchedAt.Create(b.env.Clock.Now())), store.Balances.Select(store.Balances.ID))
	if err != nil {
		t.Fatalf("create balance: %v", err)
	}
	id, _ := golem.Value(row, store.Balances.ID).Get()
	return id
}

func holdingsOf(t *testing.T, env *storetest.Env, user storetest.TestUser) map[string]store.CurrencyHolding {
	t.Helper()
	holdings, err := store.Holdings(context.Background(), env.Caller(t, user, store.ScopeRead), store.HoldingsArgs{})
	if err != nil {
		t.Fatalf("holdings: %v", err)
	}
	byCurrency := make(map[string]store.CurrencyHolding, len(holdings))
	for _, holding := range holdings {
		byCurrency[holding.Currency] = holding
	}
	return byCurrency
}

func TestHoldingsSumsTheNewestBookedBalancePerAccountPerCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	checking := book.account(t, "checking", "EUR")
	savings := book.account(t, "savings", "EUR")
	dollars := book.account(t, "dollars", "USD")
	book.balance(t, checking, "OPBD", "2026-12-04", "1.00", "EUR")
	book.balance(t, checking, "CLBD", "2026-12-04", "100.10", "EUR")
	book.balance(t, checking, "ITBD", "2026-12-03", "999.00", "EUR")
	book.balance(t, savings, "CLBD", "2026-12-01", "200.20", "EUR")
	book.balance(t, dollars, "ITBD", "2026-12-02", "50", "USD")

	holdings := holdingsOf(t, env, alice)

	eur := holdings["EUR"]
	if eur.Total.String() != "300.3" || eur.Accounts != 2 || eur.AccountsWithoutBalance != 0 {
		t.Fatalf("EUR holding = %+v, want total 300.3 over 2 accounts", eur)
	}
	if eur.OldestAsOf == nil || eur.OldestAsOf.String() != "2026-12-01" {
		t.Fatalf("EUR oldestAsOf = %v, want 2026-12-01", eur.OldestAsOf)
	}
	usd := holdings["USD"]
	if usd.Total.String() != "50" || usd.Accounts != 1 {
		t.Fatalf("USD holding = %+v, want 50 over 1 account", usd)
	}
	if len(holdings) != 2 {
		t.Fatalf("holdings = %+v, want one entry per currency", holdings)
	}
}

func TestHoldingsUsesAnAvailableBalanceWhenNoBookedBalanceExists(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	known := book.account(t, "known", "EUR")
	unknown := book.account(t, "unknown", "EUR")
	book.balance(t, known, "CLBD", "2026-12-04", "10", "EUR")
	book.balance(t, unknown, "ITAV", "2026-12-04", "5000.00", "EUR")

	eur := holdingsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "5010" || eur.Accounts != 2 || eur.AccountsWithoutBalance != 0 {
		t.Fatalf("EUR holding = %+v, want 5010 over 2 accounts using the available fallback", eur)
	}
}

func TestHoldingsDoesNotMixACurrencyIntoAnotherAccountCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "odd", "EUR")
	book.balance(t, account, "CLBD", "2026-12-04", "70.00", "USD")

	eur := holdingsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "0" || eur.AccountsWithoutBalance != 1 {
		t.Fatalf("EUR holding = %+v, want the USD balance ignored and the account reported without a balance", eur)
	}
}

func TestHoldingsRanksOnlyBalancesInTheAccountsCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "main", "EUR")
	book.balance(t, account, "CLBD", "2026-12-04", "70.00", "EUR")
	book.balance(t, account, "ITBD", "2026-12-04", "900.00", "USD")

	eur := holdingsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "70" || eur.AccountsWithoutBalance != 0 {
		t.Fatalf("EUR holding = %+v, want the matching EUR balance despite the higher-priority USD row", eur)
	}
}

func TestHoldingsExcludesAccountsWithAnUnusableCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	blank := book.account(t, "blank", "")
	book.balance(t, blank, "CLBD", "2026-12-04", "10", "EUR")
	placeholder := book.account(t, "placeholder", "XXX")
	book.balance(t, placeholder, "CLBD", "2026-12-04", "20.00", "XXX")

	if holdings := holdingsOf(t, env, alice); len(holdings) != 0 {
		t.Fatalf("holdings = %+v, want none for unusable currencies", holdings)
	}
}

func TestHoldingsNeverIncludeAnotherUsersAccounts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceBook := newHoldingsBook(t, env, alice)
	bobBook := newHoldingsBook(t, env, bob)
	aliceBook.balance(t, aliceBook.account(t, "a", "EUR"), "CLBD", "2026-12-04", "10", "EUR")
	bobBook.balance(t, bobBook.account(t, "b", "EUR"), "CLBD", "2026-12-04", "5000.00", "EUR")

	eur := holdingsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "10" || eur.Accounts != 1 {
		t.Fatalf("alice sees %+v, want only her own account", eur)
	}
}

func TestHoldingsOfAUserWithoutAccountsIsEmpty(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	holdings, err := store.Holdings(context.Background(), env.Caller(t, alice, store.ScopeRead), store.HoldingsArgs{})

	if err != nil || len(holdings) != 0 {
		t.Fatalf("holdings = %+v err = %v, want an empty list", holdings, err)
	}
}

func TestHoldingsLeadWithTheLargestBalanceMarkedAsTheDefaultAndEndWithEmptyCurrencies(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	for currency, amount := range map[string]string{"EUR": "-10", "USD": "20", "GBP": "-20", "CAD": "0", "DKK": "0"} {
		book.balance(t, book.account(t, currency, currency), "CLBD", "2026-12-04", amount, currency)
	}

	holdings, err := store.Holdings(context.Background(), env.Caller(t, alice, store.ScopeRead), store.HoldingsArgs{})
	if err != nil {
		t.Fatalf("holdings: %v", err)
	}

	order := make([]string, len(holdings))
	var defaults []string
	for i, holding := range holdings {
		order[i] = holding.Currency
		if holding.IsDefault {
			defaults = append(defaults, holding.Currency)
		}
	}
	if want := []string{"GBP", "USD", "EUR", "CAD", "DKK"}; !slices.Equal(order, want) {
		t.Fatalf("holdings order = %v, want %v", order, want)
	}
	if !slices.Equal(defaults, []string{"GBP"}) {
		t.Fatalf("default holdings = %v, want only GBP", defaults)
	}
}

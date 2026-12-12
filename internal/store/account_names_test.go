package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type namingBook struct {
	env   *storetest.Env
	owner storetest.TestUser
	ids   map[string]golem.UUID
}

type heldAccount struct {
	key         string
	accountType string
	currency    string
	iban        string
}

func newNamingBook(t *testing.T) namingBook {
	t.Helper()
	env := storetest.New(t)
	return namingBook{env: env, owner: env.AddUser(t, "alice", store.RoleMember), ids: map[string]golem.UUID{}}
}

func (b namingBook) bank(t *testing.T, name string, accounts ...heldAccount) {
	t.Helper()
	ctx := context.Background()
	session, err := b.env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(b.owner.ID), store.BankSessions.ExternalSessionID.Create(fmt.Sprintf("naming-%s-%s", b.owner.Username, name)),
		store.BankSessions.AspspName.Create(name), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(b.env.Clock.Now().Add(90*24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	for _, account := range accounts {
		row, err := b.env.System.Accounts.Create(ctx, store.Accounts.Create(
			store.Accounts.UserID.Create(b.owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key-"+account.key),
			store.Accounts.ExternalID.Create("ext-"+account.key), store.Accounts.IBAN.Create(account.iban),
			store.Accounts.Name.Create("Leo Morel"), store.Accounts.Currency.Create(account.currency), store.Accounts.AccountType.Create(account.accountType)),
			store.Accounts.Select(store.Accounts.ID))
		if err != nil {
			t.Fatalf("create account: %v", err)
		}
		b.ids[account.key], _ = golem.Value(row, store.Accounts.ID).Get()
	}
}

func (b namingBook) displayNames(t *testing.T) map[string]string {
	t.Helper()
	ids := make([]golem.UUID, 0, len(b.ids))
	for _, id := range b.ids {
		ids = append(ids, id)
	}
	loaded, err := store.LoadAccountDisplayNames(context.Background(), ids, store.AccountFieldArgs{})
	if err != nil {
		t.Fatalf("load display names: %v", err)
	}
	names := make(map[string]string, len(b.ids))
	for key, id := range b.ids {
		names[key] = loaded[id]
	}
	return names
}

func requireNames(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()
	for key, name := range want {
		if got[key] != name {
			t.Errorf("%s is named %q, want %q", key, got[key], name)
		}
	}
}

func TestAccountsAreNamedByBankTypeAndCurrency(t *testing.T) {
	book := newNamingBook(t)
	book.bank(t, "Boursorama Banque", heldAccount{key: "bourso", accountType: "CACC", currency: "EUR"}, heldAccount{key: "visa", accountType: "CARD", currency: "EUR"})
	book.bank(t, "Revolut", heldAccount{key: "rev-eur", accountType: "CACC", currency: "EUR"}, heldAccount{key: "rev-gbp", accountType: "CACC", currency: "gbp"}, heldAccount{key: "vault", accountType: "SVGS", currency: "EUR"})
	book.bank(t, "American Express", heldAccount{key: "amex", accountType: "CARD", currency: "EUR"})
	book.bank(t, "  ", heldAccount{key: "nameless", accountType: "CACC", currency: "EUR"})

	requireNames(t, book.displayNames(t), map[string]string{
		"bourso":   "Boursorama Banque",
		"visa":     "Boursorama Banque card",
		"amex":     "American Express card",
		"vault":    "Revolut EUR savings",
		"rev-eur":  "Revolut EUR",
		"rev-gbp":  "Revolut GBP",
		"nameless": "Bank",
	})
}

func TestAccountsSharingANameAreToldApartByTheEndOfTheirIBAN(t *testing.T) {
	book := newNamingBook(t)
	book.bank(t, "Boursorama Banque", heldAccount{key: "joint", accountType: "CACC", currency: "EUR", iban: "FR7600000000000000000006317"}, heldAccount{key: "own", accountType: "CACC", currency: "EUR", iban: "FR7600000000000000000001111"})
	book.bank(t, "Revolut", heldAccount{key: "rev", accountType: "CACC", currency: "EUR", iban: "FR7600000000000000000002222"})

	requireNames(t, book.displayNames(t), map[string]string{
		"joint": "Boursorama Banque •• 6317",
		"own":   "Boursorama Banque •• 1111",
		"rev":   "Revolut",
	})
}

func TestAccountNamesKeepTheBankAndTheEndOfTheIBANApart(t *testing.T) {
	book := newNamingBook(t)
	book.bank(t, "Boursorama Banque", heldAccount{key: "bourso", accountType: "CACC", currency: "EUR", iban: "FR7600000000000000000001234"})
	caller := book.env.Caller(t, book.owner, store.ScopeRead)

	names, err := store.AccountNames(context.Background(), caller)
	if err != nil {
		t.Fatalf("account names: %v", err)
	}
	if got := names[book.ids["bourso"]]; got != (store.AccountName{DisplayName: "Boursorama Banque", Bank: "Boursorama Banque", IBANTail: "•• 1234"}) {
		t.Fatalf("name = %+v", got)
	}
}

func TestAccountNamesOfAnotherUserNeverShapeYours(t *testing.T) {
	book := newNamingBook(t)
	book.bank(t, "Revolut", heldAccount{key: "mine", accountType: "CACC", currency: "EUR"})
	bob := namingBook{env: book.env, owner: book.env.AddUser(t, "bob", store.RoleMember), ids: map[string]golem.UUID{}}
	bob.bank(t, "Revolut", heldAccount{key: "bobs", accountType: "CACC", currency: "GBP"})

	if got := book.displayNames(t)["mine"]; got != "Revolut" {
		t.Fatalf("alice's account is named %q, want Revolut without bob's currency", got)
	}
	names, err := store.AccountNames(context.Background(), book.env.Caller(t, book.owner, store.ScopeRead))
	if err != nil {
		t.Fatalf("account names: %v", err)
	}
	if _, seen := names[bob.ids["bobs"]]; seen {
		t.Fatal("alice's account names include bob's account")
	}
}

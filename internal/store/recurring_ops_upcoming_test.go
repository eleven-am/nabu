package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func upcomingBillsOf(t *testing.T, env *storetest.Env, user storetest.TestUser) map[string]store.CurrencyUpcomingBills {
	t.Helper()
	bills, err := store.UpcomingBills(context.Background(), env.Caller(t, user, store.ScopeRead), store.UpcomingBillsArgs{})
	if err != nil {
		t.Fatalf("upcoming bills: %v", err)
	}
	byCurrency := make(map[string]store.CurrencyUpcomingBills, len(bills.Currencies))
	for _, bill := range bills.Currencies {
		byCurrency[bill.Currency] = bill
	}
	return byCurrency
}

func (l *recurringLedger) payFrom(account golem.UUID) {
	l.account = account
}

func TestUpcomingBillsTotalsTheOccurrencesDueWithinTheWindow(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.book(t, monthly("phone", "8.00", "2026-09-15", "2026-10-15", "2026-11-15")...)
	ledger.book(t, monthly("insurance", "90.00", "2026-09-25", "2026-10-25", "2026-11-25")...)
	ledger.reconcile(t)

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "15" || eur.Count != 2 || eur.WindowDays != 14 {
		t.Fatalf("EUR bills = %+v, want 15 over 2 occurrences (netflix, phone) within 14 days", eur)
	}
}

func TestUpcomingBillsIgnoresDismissedSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	seriesID := seriesIDOf(t, env, alice, "netflix")
	if _, err := env.System.RecurringSerieses.Update(context.Background(), store.RecurringSerieses.ByID.Value(seriesID),
		store.RecurringSerieses.Update(store.RecurringSerieses.Status.Set(store.RecurringDismissed))); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	if bills := upcomingBillsOf(t, env, alice); len(bills) != 0 {
		t.Fatalf("bills = %+v, want none for a dismissed series", bills)
	}
}

func TestUpcomingBillsExcludesAnotherUsersSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	newRecurringLedger(t, env, alice)
	bobLedger := newRecurringLedger(t, env, bob)
	bobLedger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	bobLedger.reconcile(t)

	if bills := upcomingBillsOf(t, env, alice); len(bills) != 0 {
		t.Fatalf("alice bills = %+v, want none", bills)
	}
	if bills := upcomingBillsOf(t, env, bob); bills["EUR"].Count != 1 {
		t.Fatalf("bob bills = %+v, want his own netflix", bills)
	}
}

func TestUpcomingBillsReportsAShortfallWhenThePayingAccountCannotCoverWhatIsDue(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.book(t, monthly("gym", "9.50", "2026-09-12", "2026-10-12", "2026-11-12")...)
	ledger.reconcile(t)
	book.balance(t, ledger.account, "CLBD", "2026-12-04", "12.00", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if len(eur.Shortfalls) != 1 {
		t.Fatalf("shortfalls = %+v, want one", eur.Shortfalls)
	}
	shortfall := eur.Shortfalls[0]
	if shortfall.AccountID != ledger.account || shortfall.AccountName != "Boursorama" || shortfall.Balance.String() != "12" || shortfall.Due.String() != "16.5" {
		t.Fatalf("shortfall = %+v, want Checking holding 12 against 16.5 due", shortfall)
	}
}

func TestUpcomingBillsReportsNoShortfallWhenTheBalanceCoversWhatIsDue(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	book.balance(t, ledger.account, "CLBD", "2026-12-04", "7.00", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if len(eur.Shortfalls) != 0 {
		t.Fatalf("shortfalls = %+v, want none when the balance equals what is due", eur.Shortfalls)
	}
}

func TestUpcomingBillsNeverTreatsAnUnknownBalanceAsZero(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if eur.Count != 1 || len(eur.Shortfalls) != 0 {
		t.Fatalf("EUR bills = %+v, want the bill counted without a shortfall for an account with no balance", eur)
	}
}

func TestUpcomingBillsAssignsEachSeriesToItsOwnPayingAccount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	checking := ledger.account
	savings := book.account(t, "savings", "EUR")
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.payFrom(savings)
	ledger.book(t, monthly("gym", "9.50", "2026-09-12", "2026-10-12", "2026-11-12")...)
	ledger.reconcile(t)
	book.balance(t, checking, "CLBD", "2026-12-04", "100.00", "EUR")
	book.balance(t, savings, "CLBD", "2026-12-04", "5.00", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if len(eur.Shortfalls) != 1 || eur.Shortfalls[0].AccountID != savings || eur.Shortfalls[0].Due.String() != "9.5" {
		t.Fatalf("shortfalls = %+v, want only the savings account short of the gym's 9.5", eur.Shortfalls)
	}
}

func TestUpcomingBillsNeverReportsAShortfallForACardAccount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	card := book.account(t, "amex", "EUR")
	if _, err := env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(card),
		store.Accounts.Update(store.Accounts.AccountType.Set("CARD"))); err != nil {
		t.Fatalf("make the account a card: %v", err)
	}
	ledger.payFrom(card)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	book.balance(t, card, "CLBD", "2026-12-04", "-1677.76", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if eur.Count != 1 || len(eur.Shortfalls) != 0 {
		t.Fatalf("EUR bills = %+v, want the bill counted without a shortfall for a card owing money", eur)
	}
}

func TestUpcomingBillsReportNoShortfallForACurrentAccountWithOnlyFillerBalances(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	book.balance(t, ledger.account, "OTHR", "2026-12-04", "0.000", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if eur.Count != 1 || len(eur.Shortfalls) != 0 {
		t.Fatalf("EUR bills = %+v, want the bill counted without a shortfall against a filler balance", eur)
	}
}

func TestUpcomingBillsLeaveOutALateSeriesAndItsShortfall(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	book := newHoldingsBook(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.book(t, monthly("gym", "9.50", "2026-08-02", "2026-09-02", "2026-10-02")...)
	ledger.reconcile(t)
	book.balance(t, ledger.account, "CLBD", "2026-12-04", "12.00", "EUR")

	eur := upcomingBillsOf(t, env, alice)["EUR"]

	if eur.Total.String() != "7" || eur.Count != 1 || len(eur.Shortfalls) != 0 {
		t.Fatalf("EUR bills = %+v, want netflix's 7 alone and no shortfall from the late gym", eur)
	}
}

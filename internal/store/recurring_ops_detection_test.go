package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func transfers(counterparty, amount string, dates ...string) []recurringEntry {
	entries := make([]recurringEntry, 0, len(dates))
	for _, date := range dates {
		entries = append(entries, recurringEntry{payee: counterparty, date: date, amount: amount})
	}
	return entries
}

func reconciledSeries(t *testing.T, entries ...[]recurringEntry) ([]recurringSeriesView, *storetest.Env, storetest.TestUser) {
	t.Helper()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	for _, group := range entries {
		ledger.book(t, group...)
	}
	ledger.reconcile(t)
	return recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead)), env, alice
}

func TestRentPaidByTransferIsRecurringFromItsLatestUnbrokenStreak(t *testing.T) {
	series, env, alice := reconciledSeries(t, transfers("Marchand Eloise", "760.00",
		"2026-01-02", "2026-02-06", "2026-03-24", "2026-04-24", "2026-05-25", "2026-06-24", "2026-07-24",
		"2026-10-05", "2026-11-05", "2026-12-03"))

	if len(series) != 1 {
		t.Fatalf("series = %+v, want the rent alone", series)
	}
	got := series[0]
	if got.payee != "marchandeloise" || got.frequency != store.RecurringMonthly || got.amount != "760" || got.lastSeen != "2026-12-03" || got.occurrences != 3 {
		t.Fatalf("rent series = %+v", got)
	}
	if response := recurringGraphQL(t, env, alice, `{ recurringSeries { name } }`); !strings.Contains(response, `"name":"Marchand Eloise"`) {
		t.Fatalf("response = %s, want the rent named after the person it is paid to", response)
	}
}

func TestAMonthlyPaymentLastMadeMoreThanSeventyDaysAgoIsNoLongerRecurring(t *testing.T) {
	series, _, _ := reconciledSeries(t, monthly("dupontmargaux", "548.40",
		"2026-03-23", "2026-04-23", "2026-05-23", "2026-06-23", "2026-07-23", "2026-08-24", "2026-09-23"))

	if len(series) != 0 {
		t.Fatalf("series = %+v, want nothing: the last payment was 72 days before today", series)
	}
}

func TestAMonthlyPaymentThatIsLateIsStillRecurring(t *testing.T) {
	series, env, alice := reconciledSeries(t, monthly("dupontmargaux", "548.40",
		"2026-03-23", "2026-04-23", "2026-05-23", "2026-06-23", "2026-07-23", "2026-08-24", "2026-09-23", "2026-10-26"))

	if len(series) != 1 || series[0].occurrences != 8 {
		t.Fatalf("series = %+v, want the eight payments while the November one is late", series)
	}
	if response := recurringGraphQL(t, env, alice, `{ recurringSeries { standing pricing } }`); !strings.Contains(response, `"standing":"late"`) || !strings.Contains(response, `"pricing":"fixed"`) {
		t.Fatalf("response = %s, want a late fixed series", response)
	}
}

func TestALateSeriesIsDueAgainOnceItIsPaid(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("dupontmargaux", "548.40", "2026-07-23", "2026-08-24", "2026-09-23", "2026-10-26")...)
	ledger.reconcile(t)
	if response := recurringGraphQL(t, env, alice, `{ recurringSeries { standing } }`); !strings.Contains(response, `"standing":"late"`) {
		t.Fatalf("response = %s, want the series late before it is paid", response)
	}

	ledger.book(t, monthly("dupontmargaux", "548.40", "2026-12-02")...)
	ledger.reconcile(t)

	if response := recurringGraphQL(t, env, alice, `{ recurringSeries { standing lastSeen } }`); !strings.Contains(response, `"standing":"due"`) || !strings.Contains(response, `"lastSeen":"2026-12-02"`) {
		t.Fatalf("response = %s, want the paid series due again from its December payment", response)
	}
}

func TestFrequentOrdersFromOneMerchantAreNotRecurring(t *testing.T) {
	prices := []string{"13.16", "21.40", "26.84", "9.90", "40.43", "13.35", "18.20"}
	var orders []recurringEntry
	for month := 1; month <= 11; month++ {
		for _, day := range []int{2, 5, 8, 11, 14, 17, 20, 23, 26} {
			price := prices[len(orders)%len(prices)]
			orders = append(orders, recurringEntry{payee: "pmntsbveats", date: fmt.Sprintf("2026-%02d-%02d", month, day), amount: price})
		}
	}

	series, _, _ := reconciledSeries(t, orders)

	if len(series) != 0 {
		t.Fatalf("series = %+v, want nothing for a takeaway habit", series)
	}
}

func TestASubscriptionBilledAmongPurchasesAtTheSameMerchantIsTheOnlySeries(t *testing.T) {
	subscription := monthly("applecombill", "9.99",
		"2026-01-02", "2026-02-02", "2026-03-02", "2026-04-02", "2026-05-04", "2026-06-02",
		"2026-07-02", "2026-08-02", "2026-09-02", "2026-10-02", "2026-11-02", "2026-12-02")
	purchases := []recurringEntry{
		{payee: "applecombill", date: "2026-01-03", amount: "11.99"}, {payee: "applecombill", date: "2026-01-25", amount: "11.99"},
		{payee: "applecombill", date: "2026-02-01", amount: "11.99"}, {payee: "applecombill", date: "2026-05-03", amount: "0.00"},
		{payee: "applecombill", date: "2026-08-02", amount: "0.00"}, {payee: "applecombill", date: "2026-09-16", amount: "13.99"},
		{payee: "applecombill", date: "2026-09-17", amount: "13.99"}, {payee: "applecombill", date: "2026-09-20", amount: "14.99"},
		{payee: "applecombill", date: "2026-09-21", amount: "13.99"}, {payee: "applecombill", date: "2026-09-25", amount: "14.99"},
		{payee: "applecombill", date: "2026-10-08", amount: "14.99"}, {payee: "applecombill", date: "2026-11-19", amount: "13.99"},
	}

	series, _, _ := reconciledSeries(t, subscription, purchases)

	if len(series) != 1 || series[0].amount != "9.99" || series[0].occurrences != 12 || series[0].frequency != store.RecurringMonthly {
		t.Fatalf("series = %+v, want only the 9.99 monthly subscription", series)
	}
}

func TestMovesToYourOwnAccountsAreNotRecurring(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	if _, err := env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(alice.ID), store.PayeeRules.PayeeKey.Create("alicemartin"), store.PayeeRules.OwnAccount.Create(true))); err != nil {
		t.Fatalf("mark own account: %v", err)
	}
	ledger.book(t, transfers("Alice Martin", "200.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.book(t, transfers("Carol Dupont", "450.00", "2026-09-15", "2026-10-15", "2026-11-15")...)

	ledger.reconcile(t)

	if series := recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead)); len(series) != 1 || series[0].payee != "caroldupont" {
		t.Fatalf("series = %+v, want only the transfers to Carol Dupont", series)
	}
}

func TestZeroAmountChargesAreNeverRecurring(t *testing.T) {
	series, _, _ := reconciledSeries(t, monthly("cardcheck", "0.00", "2026-09-03", "2026-10-03", "2026-11-03"))

	if len(series) != 0 {
		t.Fatalf("series = %+v, want nothing for zero-amount charges", series)
	}
}

func TestABillWhosePriceRisesKeepsOneChainThroughItsNewestPrice(t *testing.T) {
	bill := append(monthly("edfclientsparticuliers", "113.50", "2026-01-05", "2026-02-03", "2026-03-06", "2026-04-07"),
		monthly("edfclientsparticuliers", "148.00", "2026-05-04", "2026-06-03", "2026-07-06", "2026-08-03", "2026-09-03", "2026-10-05", "2026-11-03")...)
	bill = append(bill, monthly("edfclientsparticuliers", "181.41", "2026-12-03")...)

	series, _, _ := reconciledSeries(t, bill)

	if len(series) != 1 {
		t.Fatalf("series = %+v, want one electricity series", series)
	}
	if got := series[0]; got.amount != "181.41" || got.occurrences != 12 || got.lastSeen != "2026-12-03" {
		t.Fatalf("electricity series = %+v, want 113.50, 148.00 and the newest 181.41 in one chain", got)
	}
}

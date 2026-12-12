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

func TestASiblingChargeAtAnotherPriceRaisesNoPriceAlert(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ten := ledger.book(t, monthly("apple", "10.00", "2026-07-05", "2026-08-05", "2026-09-05", "2026-10-05")...)
	ledger.book(t, monthly("apple", "500.00", "2026-07-04", "2026-08-04", "2026-09-04", "2026-10-04", "2026-11-04", "2026-12-04")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	markMonthly(t, caller, ten[0])

	if alerts := alertsOf(t, env, alice); len(alerts) != 0 {
		t.Fatalf("alerts = %+v, want none", alerts)
	}
	if got := markedSeriesOf(t, caller); got.amount != "10" || got.lastSeen != "2026-10-05" || got.occurrences != 4 {
		t.Fatalf("marked = %+v, want the four payments at 10", got)
	}
}

func markWithPricing(t *testing.T, caller *store.Caller[store.Principal], eventID golem.UUID, pricing store.RecurringPricing) {
	t.Helper()
	args := store.MarkRecurringArgs{EventID: eventID, Frequency: store.RecurringMonthly, Pricing: golem.InputValueOf(pricing)}
	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, args); err != nil {
		t.Fatalf("mark %s: %v", pricing, err)
	}
}

func TestAVaryingBillAndAFixedChargeAtOnePayeeListDisjointPayments(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bills := ledger.book(t,
		recurringEntry{payee: "edf", date: "2026-08-12", amount: "84.10"}, recurringEntry{payee: "edf", date: "2026-09-14", amount: "61.75"},
		recurringEntry{payee: "edf", date: "2026-10-11", amount: "47.30"}, recurringEntry{payee: "edf", date: "2026-11-12", amount: "52.90"})
	box := ledger.book(t, monthly("edf", "10.00", "2026-08-13", "2026-09-13", "2026-10-13", "2026-11-13")...)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	markWithPricing(t, caller, bills[0], store.RecurringVarying)
	markWithPricing(t, caller, box[0], store.RecurringFixed)

	series := recurringSeriesOf(t, caller)
	if len(series) != 2 || series[0].amount != "10" || series[1].amount != "52.9" {
		t.Fatalf("series = %+v, want the 10 charge and the bill last paid 52.9", series)
	}
	slices.Reverse(box)
	if got := recurringPaymentIDs(t, caller, series[0].id); !slices.Equal(got, box) {
		t.Fatalf("fixed payments = %v, want %v", got, box)
	}
	slices.Reverse(bills)
	if got := recurringPaymentIDs(t, caller, series[1].id); !slices.Equal(got, bills) {
		t.Fatalf("varying payments = %v, want %v", got, bills)
	}
}

func TestRestoringADismissedSeriesThatHasEndedIsRefusedAndItStaysHidden(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	seriesID := recurringSeriesOf(t, caller)[0].id
	ctx := context.Background()
	if _, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	env.Clock.Advance(90 * 24 * time.Hour)

	_, err := store.Mutate(ctx, caller, store.RestoreRecurring, store.RestoreRecurringArgs{SeriesID: seriesID})

	if failure := recurringError(t, err); failure.Reason != "NO_LONGER_RECURRING" {
		t.Fatalf("reason = %q, want NO_LONGER_RECURRING (error %v)", failure.Reason, err)
	}
	if series := recurringSeriesOf(t, caller); len(series) != 1 || series[0].id != seriesID || series[0].status != store.RecurringDismissed {
		t.Fatalf("series = %+v, want the row kept dismissed", series)
	}
}

func seedDismissedSeries(t *testing.T, env *storetest.Env, owner storetest.TestUser, payee, amount, anchorOn string) {
	t.Helper()
	price, _ := golem.ParseDecimal(amount)
	on, _ := golem.ParseDate(anchorOn)
	_, err := env.System.RecurringSerieses.Create(context.Background(), store.RecurringSerieses.Create(
		store.RecurringSerieses.UserID.Create(owner.ID), store.RecurringSerieses.PayeeKey.Create(payee), store.RecurringSerieses.Currency.Create("EUR"),
		store.RecurringSerieses.Amount.Create(price), store.RecurringSerieses.Frequency.Create(store.RecurringMonthly),
		store.RecurringSerieses.Status.Create(store.RecurringDismissed), store.RecurringSerieses.Origin.Create(store.RecurringDetected),
		store.RecurringSerieses.LastSeen.Create(on), store.RecurringSerieses.Occurrences.Create(3),
		store.RecurringSerieses.PreviousAmount.CreateNull(), store.RecurringSerieses.PriceChangedOn.CreateNull(),
		store.RecurringSerieses.Pricing.Create(store.RecurringFixed), store.RecurringSerieses.AnchorOn.Create(on), store.RecurringSerieses.AnchorAmount.Create(price),
	), store.RecurringSerieses.Select(store.RecurringSerieses.ID))
	if err != nil {
		t.Fatalf("seed a dismissed series: %v", err)
	}
}

func TestRestoringASeriesBesideAnotherDismissalAtAboutItsPriceKeepsItShown(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-03", "2026-10-03", "2026-11-03")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	seriesID := recurringSeriesOf(t, caller)[0].id
	ctx := context.Background()
	if _, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	seedDismissedSeries(t, env, alice, "netflix", "7.20", "2026-03-03")

	restored, err := store.Mutate(ctx, caller, store.RestoreRecurring, store.RestoreRecurringArgs{SeriesID: seriesID})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}

	if id, _ := golem.Value(restored, store.RecurringSerieses.ID).Get(); id != seriesID {
		t.Fatalf("restore returned %v, want %v", id, seriesID)
	}
	series := recurringSeriesOf(t, caller)
	kept := slices.IndexFunc(series, func(view recurringSeriesView) bool { return view.id == seriesID })
	if kept < 0 || series[kept].status != store.RecurringActive {
		t.Fatalf("series = %+v, want %v kept active", series, seriesID)
	}
}

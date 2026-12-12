package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func recurringOffersOf(t *testing.T, eventIDs ...golem.UUID) map[golem.UUID]store.RecurringOffer {
	t.Helper()
	offers, err := store.LoadEventRecurringOffers(context.Background(), eventIDs, store.EventFieldArgs{})
	if err != nil {
		t.Fatalf("load recurring offers: %v", err)
	}
	return offers
}

func requireOffer(t *testing.T, got store.RecurringOffer, canMark bool, trackSeparately *store.RecurringFrequency) {
	t.Helper()
	if got.CanMark != canMark || (got.TrackSeparately == nil) != (trackSeparately == nil) || (got.TrackSeparately != nil && *got.TrackSeparately != *trackSeparately) {
		t.Fatalf("offer = {canMark %t, trackSeparately %v}, want {canMark %t, trackSeparately %v}", got.CanMark, got.TrackSeparately, canMark, trackSeparately)
	}
}

func offerLedger(t *testing.T) (*storetest.Env, *recurringLedger, *store.Caller[store.Principal]) {
	t.Helper()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	return env, newRecurringLedger(t, env, alice), env.Caller(t, alice, store.ScopeReadWrite)
}

func TestAUsageChargeBesideASubscriptionCanBeTrackedSeparatelyAtItsFrequency(t *testing.T) {
	_, ledger, caller := offerLedger(t)
	subscription := bookAnthropicSubscriptionAmongUsage(t, ledger)
	markMonthly(t, caller, subscription[0])
	usage := ledger.book(t, recurringEntry{payee: "anthropic", date: "2026-11-30", amount: "54.00"})
	ledger.reconcile(t)

	offers := recurringOffersOf(t, subscription[1], usage[0])

	monthly := store.RecurringMonthly
	requireOffer(t, offers[subscription[1]], false, nil)
	requireOffer(t, offers[usage[0]], true, &monthly)
	if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: usage[0], Frequency: *offers[usage[0]].TrackSeparately, Pricing: golem.InputValueOf(store.RecurringFixed)}); err != nil {
		t.Fatalf("the offered tracking was refused: %v", err)
	}
	requireOffer(t, recurringOffersOf(t, usage[0])[usage[0]], false, nil)
}

func TestAPurchaseOfAPayeeWithoutASeriesCanBeMarkedButNotTrackedBeside(t *testing.T) {
	_, ledger, _ := offerLedger(t)
	once := ledger.book(t, recurringEntry{payee: "bakery", date: "2026-11-20", amount: "4.20"})

	requireOffer(t, recurringOffersOf(t, once[0])[once[0]], true, nil)
}

func TestOnlyABookedPurchaseWithAPayeeAndAnAmountIsOfferedMarking(t *testing.T) {
	env, ledger, caller := offerLedger(t)
	pending := ledger.book(t, recurringEntry{payee: "bakery", date: "2026-11-20", amount: "4.20", pending: true})
	income := ledger.book(t, recurringEntry{payee: "employer", date: "2026-11-25", amount: "2000.00", direction: store.DirectionCredit})
	free := ledger.book(t, recurringEntry{payee: "trialshop", date: "2026-11-26", amount: "0.00"})

	if row, err := env.System.Events.FindUnique(context.Background(), store.Events.ByID.Value(free[0]), store.Events.Select(store.Events.Kind)); err != nil {
		t.Fatalf("read the free purchase: %v", err)
	} else if kind, _ := golem.Value(row, store.Events.Kind).Get(); kind != store.EventPurchase {
		t.Fatalf("the free payment is a %s, want a purchase so the old rule would have offered it", kind)
	}
	offers := recurringOffersOf(t, pending[0], income[0], free[0])

	requireOffer(t, offers[pending[0]], false, nil)
	requireOffer(t, offers[income[0]], false, nil)
	requireOffer(t, offers[free[0]], false, nil)
	for _, eventID := range []golem.UUID{pending[0], income[0], free[0]} {
		if _, err := store.Mutate(context.Background(), caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: eventID, Frequency: store.RecurringMonthly}); err == nil {
			t.Fatalf("marking %s succeeded although no marking was offered", eventID)
		}
	}
}

func TestAnEndedSeriesIsNotOfferedForTrackingBeside(t *testing.T) {
	_, ledger, caller := offerLedger(t)
	old := ledger.book(t, monthly("gym", "30.00", "2026-01-10", "2026-02-10", "2026-03-10")...)
	markMonthly(t, caller, old[0])
	later := ledger.book(t, recurringEntry{payee: "gym", date: "2026-11-15", amount: "12.00"})
	ledger.reconcile(t)

	requireOffer(t, recurringOffersOf(t, later[0])[later[0]], true, nil)
}

func TestRecurringOffersNeverMixAnotherUsersSeries(t *testing.T) {
	env, ledger, _ := offerLedger(t)
	bob := newRecurringLedger(t, env, env.AddUser(t, "bob", store.RoleMember))
	bobs := bob.book(t, monthly("netflix", "9.99", "2026-09-05", "2026-10-05", "2026-11-05")...)
	bob.reconcile(t)
	alices := ledger.book(t, recurringEntry{payee: "netflix", date: "2026-11-21", amount: "9.99"})

	requireOffer(t, recurringOffersOf(t, alices[0])[alices[0]], true, nil)
	requireOffer(t, recurringOffersOf(t, bobs[2])[bobs[2]], false, nil)
}

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestAssignPayeePublishesCategoriesWithoutWaitingForAFullLedgerRegroup(t *testing.T) {
	alice := newCategoryFixture(t, storetest.New(t), "alice")
	selected := alice.spend(t, "cinema-first", "Cinema")
	otherPayment := alice.spend(t, "cinema-second", "Cinema")
	oneOff := alice.spend(t, "cinema-third", "Cinema")
	travel := alice.categoryID(t, "Travel")
	if err := alice.assignEvent(t, oneOff, chosenCategory(travel)); err != nil {
		t.Fatal(err)
	}
	category := alice.categoryID(t, "Entertainment")
	caller := alice.caller(t)
	args := store.AssignCategoryArgs{Scope: payeeScope("cinema"), CategoryID: golem.InputValueOf(category)}
	unlock := store.LockLedgerOf(alice.owner.ID)
	done := make(chan struct{})
	result := make(chan error, 1)
	defer func() {
		unlock()
		<-done
	}()
	go func() {
		defer close(done)
		_, err := store.Mutate(context.Background(), caller, store.AssignCategory, args)
		result <- err
	}()

	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("assigning a category waited for the full ledger regroup")
	}
	for _, event := range []golem.UUID{selected, otherPayment} {
		if got := alice.eventLabel(t, event); got != "Entertainment/merchant_history" {
			t.Errorf("payment category = %q, want Entertainment from the payee rule", got)
		}
	}
	if got := alice.eventLabel(t, oneOff); got != "Travel/manual" {
		t.Errorf("one-off payment category = %q, want Travel from the manual choice", got)
	}
}

func TestAnOlderRegroupPlanCannotOverwriteAnAssignedCategory(t *testing.T) {
	alice := newCategoryFixture(t, storetest.New(t), "alice")
	event := alice.spend(t, "cinema-first", "Cinema")
	category := alice.categoryID(t, "Entertainment")
	alice.clearCategoryReason(t, event, alice.categoryID(t, "Travel"))
	writeOlderPlan, err := store.PlanLedgerRegroup(t.Context(), alice.env.System, alice.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := alice.assignPayee(t, "cinema", category); err != nil {
		t.Fatal(err)
	}

	if err := writeOlderPlan(); !errors.Is(err, store.ErrLedgerCorrectionChanged) {
		t.Fatalf("older regroup error = %v, want the stale plan refused", err)
	}
	if got := alice.eventLabel(t, event); got != "Entertainment/merchant_history" {
		t.Fatalf("payment category = %q after a stale regroup, want Entertainment", got)
	}
}

func TestAnOlderRegroupPlanCannotUndoACategoryReset(t *testing.T) {
	alice := newCategoryFixture(t, storetest.New(t), "alice")
	event := alice.spend(t, "cinema-first", "Cinema")
	category := alice.categoryID(t, "Entertainment")
	if err := alice.assignPayee(t, "cinema", category); err != nil {
		t.Fatal(err)
	}
	alice.clearCategoryReason(t, event, category)
	writeOlderPlan, err := store.PlanLedgerRegroup(t.Context(), alice.env.System, alice.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := alice.reset(t, payeeScope("cinema")); err != nil {
		t.Fatal(err)
	}

	if err := writeOlderPlan(); !errors.Is(err, store.ErrLedgerCorrectionChanged) {
		t.Fatalf("older regroup error = %v, want the stale plan refused", err)
	}
	if got := alice.eventLabel(t, event); got != "-/none" {
		t.Fatalf("payment category = %q after a stale regroup, want the reset to stand", got)
	}
}

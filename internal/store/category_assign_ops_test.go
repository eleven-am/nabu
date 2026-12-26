package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestAssignPayeeFilesEveryEventOfThePayeeAndKeepsOneOffChoices(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	automatic := alice.spend(t, "PET-1", "Petshop")
	oneOff := alice.spend(t, "PET-2", "Petshop")
	other := alice.spend(t, "MYSTERY", "Mystery")
	if err := alice.assignEvent(t, oneOff, chosenCategory(alice.categoryID(t, "Travel"))); err != nil {
		t.Fatalf("assign one event: %v", err)
	}

	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatalf("assign payee: %v", err)
	}

	if got := alice.eventLabel(t, automatic); got != "Pets/merchant_history" {
		t.Errorf("event of the payee = %s, want Pets from the payee rule", got)
	}
	if got := alice.eventLabel(t, oneOff); got != "Travel/manual" {
		t.Errorf("event filed by hand = %s, want Travel/manual kept", got)
	}
	if got := alice.eventLabel(t, other); got != "-/none" {
		t.Errorf("another payee's event = %s, want it untouched", got)
	}
}

func TestAPayeeRuleWorksForAPersonAndALandlord(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	housing := alice.categoryID(t, "Housing")
	gifts := alice.createCategory(t, "Gifts")
	rent := alice.receive(t, ledgerLine("RENT", "2026-12-01", "760.00", "DBIT", "Marchand Eloise", "VIR SEPA MARCHAND ELOISE"))
	ron := alice.receive(t, ledgerLine("RON", "2026-12-02", "100.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"))
	if got := alice.eventLabel(t, ron); got != "People/person" {
		t.Fatalf("wire to Ron before a rule = %s, want People/person", got)
	}

	if err := alice.assignPayee(t, "marchandeloise", housing); err != nil {
		t.Fatalf("file the landlord: %v", err)
	}
	if err := alice.assignPayee(t, "ronweasley", gifts); err != nil {
		t.Fatalf("file Ron: %v", err)
	}

	if got := alice.eventLabel(t, rent); got != "Housing/merchant_history" {
		t.Errorf("rent = %s, want Housing from the landlord's rule", got)
	}
	if got := alice.eventLabel(t, ron); got != "Gifts/merchant_history" {
		t.Errorf("wire to Ron = %s, want Gifts from his rule", got)
	}
	if next := alice.receive(t, ledgerLine("RENT-2", "2026-12-28", "760.00", "DBIT", "Marchand Eloise", "VIR SEPA MARCHAND ELOISE")); alice.eventLabel(t, next) != "Housing/merchant_history" {
		t.Errorf("next month's rent = %s, want the rule to keep applying", alice.eventLabel(t, next))
	}
}

func TestAssignPayeeRefusesAKeyThatIsNotAPayeeKey(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")

	for _, key := range []string{"", "  ", "Pet Shop", "!!!"} {
		if err := alice.assignPayee(t, key, pets); !errors.Is(err, golem.Reason("INVALID_PAYEE")) {
			t.Errorf("assign %q: error = %v, want INVALID_PAYEE", key, err)
		}
	}
}

func TestUncategorisingOneEventIsStickyOverTheCatalogue(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	event := alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)
	if got := alice.eventLabel(t, event); got != "Groceries/card_category" {
		t.Fatalf("before = %s, want Groceries/card_category", got)
	}

	if err := alice.assignEvent(t, event, golem.Null[golem.UUID]{}); err != nil {
		t.Fatalf("uncategorise the event: %v", err)
	}
	alice.regroup(t)

	if got := alice.eventLabel(t, event); got != "-/manual" {
		t.Errorf("uncategorised event = %s, want -/manual to survive a regroup", got)
	}
}

func TestAssignPayeeWithoutACategoryIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)

	_, err := store.Mutate(context.Background(), alice.caller(t), store.AssignCategory, store.AssignCategoryArgs{Scope: payeeScope("carrefour")})

	if !errors.Is(err, golem.Reason("INVALID_SCOPE")) {
		t.Fatalf("error = %v, want INVALID_SCOPE", err)
	}
}

func TestAssignPayeeChangesOnlyTheCallersEvents(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	pets := alice.createCategory(t, "Pets")
	mine := alice.spend(t, "PET-A", "Petshop")
	theirs := bob.spend(t, "PET-B", "Petshop")

	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatalf("assign payee: %v", err)
	}

	if got := alice.eventLabel(t, mine); got != "Pets/merchant_history" {
		t.Errorf("alice's event = %s, want Pets", got)
	}
	if got := bob.eventLabel(t, theirs); got != "-/none" {
		t.Errorf("bob's event = %s, want it untouched", got)
	}
}

func TestAssignRefusesAnotherUsersCategoryAndLeavesNoRule(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alicePets := alice.createCategory(t, "Pets")
	event := bob.spend(t, "PET-B", "Petshop")

	if err := bob.assignPayee(t, "petshop", alicePets); !errors.Is(err, golem.CodeNotFound) {
		t.Fatalf("assign payee to another user's category: error = %v, want NOT_FOUND", err)
	}
	if err := bob.assignEvent(t, event, chosenCategory(alicePets)); !errors.Is(err, golem.CodeNotFound) {
		t.Fatalf("assign event to another user's category: error = %v, want NOT_FOUND", err)
	}
	if bob.payeeCategory(t, "petshop").Valid || bob.eventLabel(t, event) != "-/none" {
		t.Fatal("a refused assignment left a rule or a category behind")
	}
}

func TestCategoryScopeNeedsExactlyOneMember(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	event := alice.spend(t, "PET", "Petshop")
	pets := alice.createCategory(t, "Pets")
	cases := map[string]store.CategoryScopeInput{
		"neither": {},
		"both":    {PayeeKey: golem.InputValueOf("petshop"), EventID: golem.InputValueOf(event)},
	}
	for name, scope := range cases {
		t.Run(name, func(t *testing.T) {
			_, assignErr := store.Mutate(context.Background(), alice.caller(t), store.AssignCategory, store.AssignCategoryArgs{Scope: scope, CategoryID: golem.InputValueOf(pets)})
			if !errors.Is(assignErr, golem.Reason("INVALID_SCOPE")) {
				t.Errorf("assign: error = %v, want INVALID_SCOPE", assignErr)
			}
			if resetErr := alice.reset(t, scope); !errors.Is(resetErr, golem.Reason("INVALID_SCOPE")) {
				t.Errorf("reset: error = %v, want INVALID_SCOPE", resetErr)
			}
		})
	}
}

func TestResetPayeeRestoresTheAutomaticCategoryAndKeepsOneOffChoices(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	automatic := alice.cardSpend(t, "CARREFOUR-1", "Carrefour", groceryStoreCode)
	oneOff := alice.cardSpend(t, "CARREFOUR-2", "Carrefour", groceryStoreCode)
	if err := alice.assignPayee(t, "carrefour", pets); err != nil {
		t.Fatal(err)
	}
	if err := alice.assignEvent(t, oneOff, chosenCategory(alice.categoryID(t, "Travel"))); err != nil {
		t.Fatal(err)
	}

	if err := alice.reset(t, payeeScope("carrefour")); err != nil {
		t.Fatalf("reset payee: %v", err)
	}

	if got := alice.eventLabel(t, automatic); got != "Groceries/card_category" {
		t.Errorf("payee event after reset = %s, want Groceries/card_category", got)
	}
	if got := alice.eventLabel(t, oneOff); got != "Travel/manual" {
		t.Errorf("one-off choice after a payee reset = %s, want it kept", got)
	}
	if alice.payeeCategory(t, "carrefour").Valid {
		t.Error("the payee rule still names a category")
	}
}

func TestResetEventFollowsThePayeeRuleThenTheCatalogue(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	event := alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)
	if err := alice.assignPayee(t, "carrefour", pets); err != nil {
		t.Fatal(err)
	}
	if err := alice.assignEvent(t, event, chosenCategory(alice.categoryID(t, "Travel"))); err != nil {
		t.Fatal(err)
	}

	if err := alice.reset(t, eventScope(event)); err != nil {
		t.Fatalf("reset event: %v", err)
	}
	if got := alice.eventLabel(t, event); got != "Pets/merchant_history" {
		t.Fatalf("after an event reset = %s, want the payee rule's Pets", got)
	}
	if err := alice.reset(t, payeeScope("carrefour")); err != nil {
		t.Fatalf("reset payee: %v", err)
	}
	if got := alice.eventLabel(t, event); got != "Groceries/card_category" {
		t.Fatalf("after both resets = %s, want the catalogue's Groceries", got)
	}
}

func TestResetEventOfAnotherUserIsNotFound(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	event := alice.spend(t, "PET", "Petshop")

	if err := bob.reset(t, eventScope(event)); !errors.Is(err, golem.CodeNotFound) {
		t.Fatalf("reset of another user's event: error = %v, want NOT_FOUND", err)
	}
	if err := bob.assignEvent(t, event, chosenCategory(bob.categoryID(t, "Travel"))); !errors.Is(err, golem.CodeNotFound) {
		t.Fatalf("assign of another user's event: error = %v, want NOT_FOUND", err)
	}
}

func TestAPayeeRuleBeatsTheCatalogue(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	event := alice.cardSpend(t, "SNCF", "SNCF Voyageurs", railwayCode)
	if got := alice.eventLabel(t, event); got != "Transport/card_category" {
		t.Fatalf("before a rule = %s, want Transport/card_category", got)
	}

	if err := alice.assignPayee(t, "sncfvoyageurs", pets); err != nil {
		t.Fatal(err)
	}

	if got := alice.eventLabel(t, event); got != "Pets/merchant_history" {
		t.Fatalf("with a payee rule = %s, want the rule's Pets", got)
	}
}

func TestAssignPayeeUpdatesRecentEventsAndQueuesTheRemainingHistory(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	const events = 450
	lines := make([]enablebanking.TransactionEntry, events)
	firstDate := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i := range lines {
		date := firstDate.AddDate(0, 0, i).Format(time.DateOnly)
		lines[i] = ledgerLine(fmt.Sprintf("BULK-%d", i), date, "10.00", "DBIT", "Petshop", fmt.Sprintf("Petshop %d", i))
	}
	newest := alice.receive(t, lines...)
	oldest := alice.eventOfLine(t, lines[0].EntryReference)

	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatalf("assign payee over %d events: %v", events, err)
	}

	if got := alice.eventLabel(t, newest); got != "Pets/merchant_history" {
		t.Errorf("newest event category after assignment = %s, want Pets", got)
	}
	if got := alice.eventLabel(t, oldest); got != "-/none" {
		t.Errorf("oldest event category before regroup = %s, want the prior category", got)
	}

	env.StartWorker(t)
	filter := store.Events.Where(golem.And(store.Events.UserID.Eq(alice.owner.ID), store.Events.CategoryID.Eq(pets)))
	ctx, cancel := context.WithTimeout(t.Context(), regroupJobWait)
	defer cancel()
	for {
		filed, err := env.System.Events.Count(ctx, filter)
		if err != nil {
			t.Fatalf("count categorised events: %v", err)
		}
		if filed == events {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%d events carry the payee's category after regroup, want %d", filed, events)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestFilingAPayeeNoPaymentGoesToIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")

	if err := alice.assignPayee(t, "nobody", pets); !errors.Is(err, golem.Reason("UNKNOWN_PAYEE")) {
		t.Fatalf("filing a payee with no payment: error = %v, want UNKNOWN_PAYEE", err)
	}
	if err := alice.reset(t, payeeScope("nobody")); !errors.Is(err, golem.Reason("UNKNOWN_PAYEE")) {
		t.Fatalf("resetting a payee with no payment: error = %v, want UNKNOWN_PAYEE", err)
	}
	if alice.payeeCategory(t, "nobody").Valid {
		t.Fatal("a refused filing left a rule behind")
	}
}

func TestFilingAMergedAwayPayeeFilesThePayeeItWasMergedInto(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	ireland := alice.spend(t, "IE", "Anthropic Ireland")
	alice.spend(t, "US", "Anthropic")
	if _, err := store.Mutate(context.Background(), alice.caller(t), store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropicireland", SameAs: "anthropic"}); err != nil {
		t.Fatal(err)
	}

	if err := alice.assignPayee(t, "anthropicireland", pets); err != nil {
		t.Fatalf("file the merged-away payee: %v", err)
	}

	if got := alice.eventLabel(t, ireland); got != "Pets/merchant_history" {
		t.Errorf("event of the merged-away payee = %s, want Pets from the payee it was merged into", got)
	}
	if alice.payeeCategory(t, "anthropic") != chosenCategory(pets) {
		t.Error("the rule was not written on the payee the events carry")
	}
}

func TestAPayeeRuleFilesMoneyInFromThatPayeeToo(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	gifts := alice.createCategory(t, "Gifts")
	paid := alice.receive(t, ledgerLine("OUT", "2026-12-01", "100.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"))
	back := alice.receive(t, ledgerLine("BACK", "2026-12-05", "40.00", "CRDT", "Ron Weasley", "VIR SEPA Ron"))
	gift := alice.receive(t, ledgerLine("GIFT", "2026-12-06", "500.00", "CRDT", "Ron Weasley", "VIR SEPA Ron"))

	if err := alice.assignPayee(t, "ronweasley", gifts); err != nil {
		t.Fatal(err)
	}

	for name, event := range map[string]golem.UUID{"payment": paid, "refund": back, "income": gift} {
		if got := alice.eventLabel(t, event); got != "Gifts/merchant_history" {
			t.Errorf("%s from a filed payee = %s, want Gifts from the payee rule", name, got)
		}
	}
}

func TestAssignRefusesAMoveBetweenOwnAccounts(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	move := alice.spend(t, "MOVE", "Savings")
	if _, err := env.System.Events.Update(context.Background(), store.Events.ByID.Value(move), store.Events.Update(store.Events.Kind.Set(store.EventMove))); err != nil {
		t.Fatalf("turn the event into a move: %v", err)
	}

	err := alice.assignEvent(t, move, chosenCategory(alice.categoryID(t, "Travel")))

	if err == nil || !strings.Contains(err.Error(), "a move between your own accounts has no category") {
		t.Fatalf("assigning a category to a move gave %v, want a refusal", err)
	}
	if got := alice.eventLabel(t, move); got != "-/none" {
		t.Errorf("the move is %s, want it left uncategorised", got)
	}
}

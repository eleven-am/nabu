package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (f categoryFixture) assignSimilar(t *testing.T, payeeKey string, categoryID golem.UUID) (int32, error) {
	t.Helper()
	f.regroup(t)
	return store.Mutate(context.Background(), f.caller(t), store.AssignCategoryToSimilarPayees,
		store.AssignCategoryToSimilarPayeesArgs{PayeeKey: payeeKey, CategoryID: categoryID})
}

func (f categoryFixture) similarOutside(t *testing.T, payeeKey string, categoryID golem.UUID) []store.SimilarPayee {
	t.Helper()
	f.regroup(t)
	payees, err := store.EveryPage(context.Background(), f.caller(t), store.SimilarPayees,
		store.SimilarPayeesArgs{PayeeKey: payeeKey, CategoryID: golem.InputValueOf(categoryID)})
	if err != nil {
		t.Fatalf("similar payees of %s outside a category: %v", payeeKey, err)
	}
	return payees
}

func TestFilingSimilarPayeesFilesEverySimilarPayeePastOnePage(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	keys := make([]string, 61)
	for i := range keys {
		keys[i] = fmt.Sprintf("ps%04d", i)
	}
	alice.payeesNamed(t, "Pet Shop", append([]string{"petshop"}, keys...)...)
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatal(err)
	}

	filed, err := alice.assignSimilar(t, "petshop", pets)

	if err != nil || filed != int32(len(keys)) {
		t.Fatalf("filed = %d, %v; want %d", filed, err, len(keys))
	}
	for _, key := range keys {
		if alice.payeeCategory(t, key) != chosenCategory(pets) {
			t.Fatalf("%s was not filed under Pets", key)
		}
	}
	if left := alice.similarOutside(t, "petshop", pets); len(left) != 0 {
		t.Fatalf("similar payees left = %v, want none", similarKeys(left))
	}
}

func TestFilingSimilarPayeesSkipsThoseAlreadyMostlyInTheCategory(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone", "pstwo")
	lines := []string{alice.pay(t, payment{payee: "psone", amount: "9.00"}), alice.pay(t, payment{payee: "psone", amount: "9.00"})}
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	for _, line := range lines {
		if err := alice.assignEvent(t, alice.eventOfLine(t, line), chosenCategory(pets)); err != nil {
			t.Fatal(err)
		}
	}
	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatal(err)
	}

	offered := similarKeys(alice.similarOutside(t, "petshop", pets))
	filed, err := alice.assignSimilar(t, "petshop", pets)

	if fmt.Sprint(offered) != "[pstwo]" || err != nil || filed != 1 || alice.payeeCategory(t, "psone").Valid {
		t.Fatalf("offered %v, filed %d (%v), psone rule %v; want only pstwo offered and filed", offered, filed, err, alice.payeeCategory(t, "psone"))
	}
}

func TestFilingSimilarPayeesUnderAnotherUsersCategoryFilesNothing(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone")
	bobsPets := bob.createCategory(t, "Pets")

	_, err := alice.assignSimilar(t, "petshop", bobsPets)

	if err == nil || alice.payeeCategory(t, "psone").Valid {
		t.Fatalf("error = %v, psone rule %v; want a refusal and no rule", err, alice.payeeCategory(t, "psone"))
	}
}

func TestFilingSimilarPayeesIsRefusedForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone")
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)

	_, err := store.Mutate(context.Background(), env.Caller(t, alice.owner, store.ScopeRead), store.AssignCategoryToSimilarPayees,
		store.AssignCategoryToSimilarPayeesArgs{PayeeKey: "petshop", CategoryID: pets})

	if !errors.Is(err, golem.CodeForbidden) || alice.payeeCategory(t, "psone").Valid {
		t.Fatalf("error = %v; want FORBIDDEN and no rule", err)
	}
}

func TestFilingSimilarPayeesRefusesMoreThanOneFilingCanHoldAndFilesNothing(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	keys := make([]string, 501)
	for i := range keys {
		keys[i] = fmt.Sprintf("ps%04d", i)
	}
	alice.payeesNamed(t, "Pet Shop", append([]string{"petshop"}, keys...)...)
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatal(err)
	}

	filed, err := alice.assignSimilar(t, "petshop", pets)

	refused := refusalOf(t, err)
	if filed != 0 || refused.Code != golem.CodeBadUserInput || refused.Reason != "TOO_MANY_PAYEES" {
		t.Fatalf("filed = %d, refusal %s/%s; want 0 filed and BAD_USER_INPUT/TOO_MANY_PAYEES", filed, refused.Code, refused.Reason)
	}
	if alice.payeeCategory(t, keys[0]).Valid {
		t.Fatal("a similar payee was filed although the filing was refused")
	}
}

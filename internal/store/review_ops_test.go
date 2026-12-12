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

type payment struct {
	payee     string
	amount    string
	currency  string
	date      string
	direction store.Direction
}

func (f categoryFixture) pay(t *testing.T, p payment) string {
	t.Helper()
	if p.currency == "" {
		p.currency = "EUR"
	}
	if p.date == "" {
		p.date = "2026-12-01"
	}
	indicator := "DBIT"
	if p.direction == store.DirectionCredit {
		indicator = "CRDT"
	}
	count, err := f.env.System.Records.Count(context.Background(), store.Records.Where(store.Records.UserID.Eq(f.owner.ID)))
	if err != nil {
		t.Fatalf("count records: %v", err)
	}
	entryReference := fmt.Sprintf("%s-%d", f.owner.Username, count)
	line := ledgerLine(entryReference, p.date, p.amount, indicator, p.payee, p.payee)
	line.TransactionAmount.Currency = p.currency
	fetch := store.RecordFetch{Records: fetchedRecords(t, line), ObservedAt: f.env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), f.env.System, f.owner.ID, f.accountID, fetch); err != nil {
		t.Fatalf("pay %s: %v", p.payee, err)
	}
	return entryReference
}

func (f categoryFixture) uncategorisedPayees(t *testing.T) []store.UncategorisedPayee {
	t.Helper()
	f.regroup(t)
	payees, err := store.EveryPage(context.Background(), f.caller(t), store.UncategorisedPayees, store.UncategorisedPayeesArgs{})
	if err != nil {
		t.Fatalf("uncategorised payees: %v", err)
	}
	return payees
}

func (f categoryFixture) similarPayees(t *testing.T, payeeKey string) []store.SimilarPayee {
	t.Helper()
	f.regroup(t)
	payees, err := store.EveryPage(context.Background(), f.caller(t), store.SimilarPayees, store.SimilarPayeesArgs{PayeeKey: payeeKey})
	if err != nil {
		t.Fatalf("similar payees of %s: %v", payeeKey, err)
	}
	return payees
}

func (f categoryFixture) assignPayees(t *testing.T, payeeKeys []string, categoryID golem.UUID) error {
	t.Helper()
	f.regroup(t)
	_, err := store.Mutate(context.Background(), f.caller(t), store.AssignCategoryToPayees,
		store.AssignCategoryToPayeesArgs{PayeeKeys: payeeKeys, CategoryID: golem.InputValueOf(categoryID)})
	return err
}

func (f categoryFixture) lineLabel(t *testing.T, entryReference string) string {
	t.Helper()
	return f.eventLabel(t, f.eventOfLine(t, entryReference))
}

func uncategorisedKeys(payees []store.UncategorisedPayee) []string {
	keys := make([]string, len(payees))
	for i, payee := range payees {
		keys[i] = "<other>"
		if payee.PayeeKey != nil {
			keys[i] = *payee.PayeeKey
		}
	}
	return keys
}

func similarKeys(payees []store.SimilarPayee) []string {
	keys := make([]string, len(payees))
	for i, payee := range payees {
		keys[i] = payee.PayeeKey
	}
	return keys
}

func (f categoryFixture) payeesNamed(t *testing.T, lookupName string, keys ...string) {
	t.Helper()
	for _, key := range keys {
		f.pay(t, payment{payee: key, amount: "5.00"})
		f.knowPayee(t, payeeIdentitySeed{key: key, displayName: key, descriptorNormalized: lookupName})
	}
}

func TestSimilarPayeesShareALookupName(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Deliveroo", "xk4821")
	alice.payeesNamed(t, "deliveroo", "xk9000")
	alice.payeesNamed(t, "Other", "plain")

	got := similarKeys(alice.similarPayees(t, "xk4821"))

	if fmt.Sprint(got) != "[xk9000]" {
		t.Fatalf("similar payees = %v, want [xk9000]", got)
	}
}

func TestSimilarPayeesNoLongerFollowASharedWebsite(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	for _, key := range []string{"petshop", "psshop"} {
		alice.pay(t, payment{payee: key, amount: "5.00"})
		alice.knowPayee(t, payeeIdentitySeed{key: key, displayName: key, domain: "petshop.example"})
	}

	if got := alice.similarPayees(t, "petshop"); len(got) != 0 {
		t.Fatalf("similar payees = %v, want none: a shared website merges payees instead", similarKeys(got))
	}
}

func TestSimilarPayeesExcludesTheSourceAndFiledPayees(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone", "pstwo")
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignPayee(t, "psone", pets); err != nil {
		t.Fatal(err)
	}

	got := similarKeys(alice.similarPayees(t, "petshop"))

	if fmt.Sprint(got) != "[pstwo]" {
		t.Fatalf("similar payees = %v, want [pstwo] without the source and the filed payee", got)
	}
}

func TestSimilarPayeesNeverShowsAnotherUsersPayees(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alice.payeesNamed(t, "Pet Shop", "petshop")
	bob.payeesNamed(t, "Pet Shop", "petshop", "psone")

	if got := alice.similarPayees(t, "petshop"); len(got) != 0 {
		t.Fatalf("similar payees = %v, want none from another user's data", similarKeys(got))
	}
}

func TestSimilarPayeesReportTheirCurrentCategoryAndPaymentCount(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone")
	alice.pay(t, payment{payee: "psone", amount: "9.00"})
	chosen := alice.pay(t, payment{payee: "psone", amount: "9.00"})
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignEvent(t, alice.eventOfLine(t, chosen), chosenCategory(pets)); err != nil {
		t.Fatal(err)
	}

	got := alice.similarPayees(t, "petshop")

	if len(got) != 1 || got[0].PaymentCount != 3 || got[0].Name != "psone" {
		t.Fatalf("similar payees = %+v, want psone with 3 payments", got)
	}
	if got[0].Category != nil {
		t.Fatalf("category = %+v, want none while most payments are uncategorised", got[0].Category)
	}
}

func TestSimilarPayeesRefuseAKeyThatIsNotAPayeeKey(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")

	_, err := store.EveryPage(context.Background(), alice.caller(t), store.SimilarPayees, store.SimilarPayeesArgs{PayeeKey: "  "})

	if !errors.Is(err, golem.Reason("INVALID_PAYEE")) {
		t.Fatalf("error = %v, want INVALID_PAYEE", err)
	}
}

func TestUncategorisedPayeesListsOnlyUncategorisedPurchases(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "Mystery", amount: "10.00"})
	alice.pay(t, payment{payee: "Refunded", amount: "10.00", direction: store.DirectionCredit})
	alice.pay(t, payment{payee: "Petshop", amount: "10.00"})
	chosen := alice.pay(t, payment{payee: "Mystery", amount: "3.00"})
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatal(err)
	}
	if err := alice.assignEvent(t, alice.eventOfLine(t, chosen), chosenCategory(pets)); err != nil {
		t.Fatal(err)
	}

	payees := alice.uncategorisedPayees(t)

	if len(payees) != 1 || *payees[0].PayeeKey != "mystery" || payees[0].PaymentCount != 1 {
		t.Fatalf("uncategorised payees = %+v, want only mystery with its one uncategorised purchase", payees)
	}
}

func TestUncategorisedPayeesIncludePeopleAndLandlordsLeftUnfiled(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.receive(t, ledgerLine("RENT", "2026-12-01", "760.00", "DBIT", "Marchand Eloise", "VIR SEPA MARCHAND ELOISE"))
	if err := alice.reset(t, payeeScope("marchandeloise")); err != nil {
		t.Fatal(err)
	}
	if err := alice.assignEvent(t, alice.eventOfLine(t, "RENT"), golem.Null[golem.UUID]{}); err != nil {
		t.Fatal(err)
	}

	got := uncategorisedKeys(alice.uncategorisedPayees(t))

	if fmt.Sprint(got) != "[marchandeloise]" {
		t.Fatalf("uncategorised payees = %v, want the landlord listed by payee key", got)
	}
}

func TestUncategorisedPayeesBreaksPaymentCountTiesByPayeeKey(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "small", amount: "5.00"})
	alice.pay(t, payment{payee: "bravo", amount: "20.00"})
	alice.pay(t, payment{payee: "alpha", amount: "20.00"})
	alice.pay(t, payment{payee: "large", amount: "50.00"})

	got := uncategorisedKeys(alice.uncategorisedPayees(t))

	if fmt.Sprint(got) != "[alpha bravo large small]" {
		t.Fatalf("order = %v, want [alpha bravo large small]", got)
	}
}

func TestUncategorisedPayeesSumsPerCurrencyAndReportsTheLastDate(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "shop", amount: "10.00", date: "2026-11-02"})
	alice.pay(t, payment{payee: "shop", amount: "15.50", date: "2026-12-04"})
	alice.pay(t, payment{payee: "shop", amount: "7.00", currency: "USD", date: "2026-10-01"})
	alice.knowPayee(t, payeeIdentitySeed{key: "shop", displayName: "The Shop"})

	payees := alice.uncategorisedPayees(t)

	if len(payees) != 1 {
		t.Fatalf("payees = %+v, want one", payees)
	}
	shop := payees[0]
	totals := map[string]string{}
	for _, total := range shop.Totals {
		totals[total.Currency] = total.Total.String()
	}
	if shop.Name != "The Shop" || shop.PaymentCount != 3 || shop.LastBookedOn.String() != "2026-12-04" || fmt.Sprint(totals) != "map[EUR:25.5 USD:7]" {
		t.Fatalf("shop = %+v with totals %v, want The Shop, 3 payments, last 2026-12-04, EUR 25.5 and USD 7", shop, totals)
	}
}

func TestUncategorisedPayeesBelongToTheCaller(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	bob.pay(t, payment{payee: "bobshop", amount: "10.00"})
	bob.regroup(t)

	if got := alice.uncategorisedPayees(t); len(got) != 0 {
		t.Fatalf("alice sees %v, want none of bob's payees", uncategorisedKeys(got))
	}
}

func TestUncategorisedPayeesIsInvalidatedByAnAssignment(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "mystery", amount: "10.00"})
	alice.regroup(t)
	pets := alice.createCategory(t, "Pets")
	publishEvents(t, env)
	stream := openLiveStream(t, env, alice.owner, store.OpenUncategorisedPayeesInvalidations)

	if err := alice.assignPayee(t, "mystery", pets); err != nil {
		t.Fatal(err)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("uncategorisedPayees was not invalidated by an assignment")
	}
}

func TestUncategorisedPayeesIsInvalidatedByAPayeeRename(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "mystery", amount: "10.00"})
	alice.regroup(t)
	alice.knowPayee(t, payeeIdentitySeed{key: "mystery", displayName: "Mystery"})
	publishEvents(t, env)
	stream := openLiveStream(t, env, alice.owner, store.OpenUncategorisedPayeesInvalidations)

	_, err := env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(alice.owner.ID), store.PayeeIdentities.UpdateMany(store.PayeeIdentities.DisplayName.Set("Mystery Ltd")))
	if err != nil {
		t.Fatalf("rename payee: %v", err)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("uncategorisedPayees was not invalidated by a payee rename")
	}
}

func TestUncategorisedPayeesIgnoresAnotherUsersChanges(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	publishEvents(t, env)
	stream := openLiveStream(t, env, alice.owner, store.OpenUncategorisedPayeesInvalidations)

	bob.pay(t, payment{payee: "bobshop", amount: "10.00"})
	bob.regroup(t)

	if invalidatedWithin(stream, quietPeriod) {
		t.Fatal("uncategorisedPayees was invalidated by another user's changes")
	}
}

func TestAssignCategoryToPayeesFilesEachPayeesEvents(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	first := alice.pay(t, payment{payee: "psone", amount: "10.00"})
	second := alice.pay(t, payment{payee: "pstwo", amount: "10.00"})
	untouched := alice.pay(t, payment{payee: "other", amount: "10.00"})
	pets := alice.createCategory(t, "Pets")

	if err := alice.assignPayees(t, []string{"psone", "pstwo"}, pets); err != nil {
		t.Fatal(err)
	}

	if alice.payeeCategory(t, "psone") != chosenCategory(pets) || alice.payeeCategory(t, "pstwo") != chosenCategory(pets) {
		t.Fatal("assigning to payees did not file each payee")
	}
	if alice.lineLabel(t, first) != "Pets/merchant_history" || alice.lineLabel(t, second) != "Pets/merchant_history" || alice.lineLabel(t, untouched) != "-/none" {
		t.Fatalf("labels = %s, %s, %s; want Pets twice and -/none for the unlisted payee", alice.lineLabel(t, first), alice.lineLabel(t, second), alice.lineLabel(t, untouched))
	}
}

func TestAssignCategoryToPayeesKeepsOneOffChoices(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	chosen := alice.pay(t, payment{payee: "psone", amount: "10.00"})
	automatic := alice.pay(t, payment{payee: "psone", amount: "10.00"})
	pets := alice.createCategory(t, "Pets")
	alice.regroup(t)
	if err := alice.assignEvent(t, alice.eventOfLine(t, chosen), chosenCategory(alice.categoryID(t, "Dining"))); err != nil {
		t.Fatal(err)
	}

	if err := alice.assignPayees(t, []string{"psone"}, pets); err != nil {
		t.Fatal(err)
	}

	if alice.lineLabel(t, chosen) != "Dining/manual" || alice.lineLabel(t, automatic) != "Pets/merchant_history" {
		t.Fatalf("labels = %s, %s; want Dining/manual and Pets/merchant_history", alice.lineLabel(t, chosen), alice.lineLabel(t, automatic))
	}
}

func TestAssignCategoryToPayeesRefusesMoreThanFiftyKeys(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	keys := make([]string, 51)
	for i := range keys {
		keys[i] = fmt.Sprintf("payee%02d", i)
	}

	err := alice.assignPayees(t, keys, pets)

	if !errors.Is(err, golem.Reason("TOO_MANY_PAYEES")) || alice.payeeCategory(t, "payee00").Valid {
		t.Fatalf("error = %v; want TOO_MANY_PAYEES and no rule", err)
	}
}

func TestAssignCategoryToPayeesRefusesAKeyThatIsNotAPayeeKeyAndLeavesNoRule(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")

	for _, keys := range [][]string{{"psone", "  "}, {"psone", "PS7788"}} {
		err := alice.assignPayees(t, keys, pets)
		if !errors.Is(err, golem.Reason("INVALID_PAYEE")) || alice.payeeCategory(t, "psone").Valid {
			t.Fatalf("assign %q: error = %v; want INVALID_PAYEE and no rule", keys, err)
		}
	}
}

func TestAssignCategoryToPayeesRefusesAnotherUsersCategory(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alicePets := alice.createCategory(t, "Pets")
	line := bob.pay(t, payment{payee: "psone", amount: "10.00"})

	err := bob.assignPayees(t, []string{"psone"}, alicePets)

	if !errors.Is(err, golem.CodeNotFound) || bob.payeeCategory(t, "psone").Valid || bob.lineLabel(t, line) != "-/none" {
		t.Fatalf("error = %v; want NOT_FOUND and no change", err)
	}
}

func TestAssignCategoryToPayeesDoesNotTouchAnotherUsersPayees(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	line := bob.pay(t, payment{payee: "psone", amount: "10.00"})
	bob.regroup(t)
	pets := alice.createCategory(t, "Pets")

	if err := alice.assignPayees(t, []string{"psone"}, pets); !errors.Is(err, golem.Reason("UNKNOWN_PAYEE")) {
		t.Fatalf("alice filing a payee only bob pays: error = %v, want UNKNOWN_PAYEE", err)
	}

	if bob.payeeCategory(t, "psone").Valid || bob.lineLabel(t, line) != "-/none" {
		t.Fatal("alice's batch assignment reached bob's data")
	}
}

func TestAssignCategoryToPayeesIsRefusedForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")

	_, err := store.Mutate(context.Background(), env.Caller(t, alice.owner, store.ScopeRead), store.AssignCategoryToPayees,
		store.AssignCategoryToPayeesArgs{PayeeKeys: []string{"psone"}, CategoryID: golem.InputValueOf(pets)})

	if !errors.Is(err, golem.CodeForbidden) || alice.payeeCategory(t, "psone").Valid {
		t.Fatalf("error = %v; want FORBIDDEN and no rule", err)
	}
}

func TestUncategorisedPayeesRanksByPaymentCountWhateverTheCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "tokyo", amount: "5000.00", currency: "JPY"})
	alice.pay(t, payment{payee: "cafe", amount: "5.00"})
	alice.pay(t, payment{payee: "cafe", amount: "5.00"})
	alice.pay(t, payment{payee: "bakery", amount: "500.00"})

	got := uncategorisedKeys(alice.uncategorisedPayees(t))

	if fmt.Sprint(got) != "[cafe bakery tokyo]" {
		t.Fatalf("order = %v, want [cafe bakery tokyo] by payment count then payee key", got)
	}
}

func TestUncategorisedPayeesListEveryCurrencyOfAPayeeAndEveryPayeePastTwoHundred(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	for i := 0; i < 199; i++ {
		alice.pay(t, payment{payee: fmt.Sprintf("p%03d", i), amount: "1.00"})
	}
	alice.pay(t, payment{payee: "edge", amount: "3.00"})
	alice.pay(t, payment{payee: "edge", amount: "4.00", currency: "USD"})
	alice.pay(t, payment{payee: "zzlast", amount: "1.00"})

	payees := alice.uncategorisedPayees(t)

	if len(payees) != 201 || *payees[0].PayeeKey != "edge" || len(payees[0].Totals) != 2 || payees[0].PaymentCount != 2 {
		t.Fatalf("got %d payees, first %+v; want 201 with edge first and both currencies", len(payees), payees[0])
	}
	if *payees[200].PayeeKey != "zzlast" {
		t.Fatalf("last payee = %s, want the last-ranked zzlast still listed", *payees[200].PayeeKey)
	}
}

func TestSimilarPayeesCountEveryPaymentWhateverTheNumberOfCategories(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone")
	lines := make([]string, 24)
	for i := range lines {
		lines[i] = alice.pay(t, payment{payee: "psone", amount: "1.00"})
	}
	alice.regroup(t)
	for i, line := range lines {
		category := alice.createCategory(t, fmt.Sprintf("Cat%02d", i))
		if err := alice.assignEvent(t, alice.eventOfLine(t, line), chosenCategory(category)); err != nil {
			t.Fatal(err)
		}
	}

	got := alice.similarPayees(t, "petshop")

	if len(got) != 1 || got[0].PaymentCount != 25 {
		t.Fatalf("similar payees = %+v, want psone with all 25 payments", got)
	}
}

func TestSimilarPayeesIsInvalidatedWhenASiblingIsFiled(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.payeesNamed(t, "Pet Shop", "petshop", "psone")
	alice.regroup(t)
	pets := alice.createCategory(t, "Pets")
	publishEvents(t, env)
	stream, err := store.OpenSimilarPayeesInvalidations(context.Background(), alice.caller(t), "petshop")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })

	if err := alice.assignPayee(t, "psone", pets); err != nil {
		t.Fatal(err)
	}

	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("similarPayees was not invalidated by filing a sibling payee")
	}
}

func TestUncategorisedPayeesGroupsKeylessPurchasesLastAsOtherPayments(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.pay(t, payment{payee: "", amount: "5.00", date: "2026-12-03"})
	alice.pay(t, payment{payee: "", amount: "6.00", currency: "USD", date: "2026-12-05"})
	alice.pay(t, payment{payee: "", amount: "7.00"})
	alice.pay(t, payment{payee: "named", amount: "1.00"})

	payees := alice.uncategorisedPayees(t)

	if len(payees) != 2 || *payees[0].PayeeKey != "named" {
		t.Fatalf("payees = %v, want named first", uncategorisedKeys(payees))
	}
	other := payees[1]
	totals := map[string]string{}
	for _, total := range other.Totals {
		totals[total.Currency] = total.Total.String()
	}
	if other.PayeeKey != nil || other.Name != "Other payments" || other.PaymentCount != 3 || other.LastBookedOn.String() != "2026-12-05" || fmt.Sprint(totals) != "map[EUR:12 USD:6]" {
		t.Fatalf("other payments = %+v with totals %v, want 3 payments, last 2026-12-05, EUR 12 and USD 6, no payeeKey", other, totals)
	}
}

func uncategorisedSpending(summary store.MonthlySummaryResult) []store.CategoryTotal {
	var lines []store.CategoryTotal
	for _, line := range summary.Categories {
		if line.Category == nil {
			lines = append(lines, line)
		}
	}
	return lines
}

func (f ledgerFixture) reviewPayees(t *testing.T) []string {
	t.Helper()
	payees, err := store.EveryPage(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), store.UncategorisedPayees, store.UncategorisedPayeesArgs{})
	if err != nil {
		t.Fatalf("uncategorised payees: %v", err)
	}
	return uncategorisedKeys(payees)
}

func (f ledgerFixture) uncategorisedOverview(t *testing.T) []store.CategoryTotal {
	t.Helper()
	summary, err := store.Query(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), store.MonthlySummary, store.MonthlySummaryArgs{Year: 2026, Month: 12})
	if err != nil {
		t.Fatalf("monthly summary: %v", err)
	}
	return uncategorisedSpending(summary)
}

func TestReviewListsExactlyThePayeesOverviewCoverageCounts(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	pending := ledgerLine("LATE", "2026-12-06", "6.00", "DBIT", "Late Cafe", "CARTE 06/12/26 LATE CAFE")
	pending.Status = "PDNG"
	fixture.bankSends(t, fixture.card, pending)
	fixture.bankSends(t, fixture.current,
		ledgerLine("SHOP", "2026-12-01", "10.00", "DBIT", "Mystery Shop", "VIR SEPA Mystery Shop"),
		ledgerLine("SHOP-BACK", "2026-12-05", "4.00", "CRDT", "Mystery Shop", "VIR SEPA Mystery Shop"),
		ledgerLine("BISTRO", "2026-12-02", "23.00", "DBIT", "Corner Bistro", "CARTE 02/12/26 CORNER BISTRO"),
		ledgerLine("PAY", "2026-12-04", "900.00", "CRDT", "Fondation", "VIR SEPA Fondation"),
		ledgerLine("WIRE", "2026-12-07", "300.00", "DBIT", "Dupont Holding SAS", "VIR SEPA Dupont Holding SAS"),
	)
	fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-12-07", "300.00", "CRDT", "Dupont Holding SAS", "VIR SEPA Dupont Holding SAS"))
	fixture.regroup(t)
	if wire := fixture.eventOf(t, fixture.recordID(t, fixture.current, "WIRE")); wire.doubt != store.DoubtPossibleMove || wire.category.Valid {
		t.Fatalf("wire = %+v, want an uncategorised possible move", wire)
	}

	review := fixture.reviewPayees(t)
	if fmt.Sprint(review) != "[cornerbistro]" || len(fixture.uncategorisedOverview(t)) == 0 {
		t.Fatalf("review = %v, overview uncategorised = %+v, want both to show only the counted unfiled payees", review, fixture.uncategorisedOverview(t))
	}
	_, err := store.Mutate(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeReadWrite), store.AssignCategoryToPayees,
		store.AssignCategoryToPayeesArgs{PayeeKeys: review, CategoryID: golem.InputValueOf(fixture.categoryNamed(t, "Shopping"))})
	if err != nil {
		t.Fatal(err)
	}

	if lines := fixture.uncategorisedOverview(t); len(lines) != 0 {
		t.Fatalf("after filing every reviewed payee the overview still has uncategorised spending %+v", lines)
	}
	if left := fixture.reviewPayees(t); len(left) != 0 {
		t.Fatalf("review still lists %v", left)
	}
}

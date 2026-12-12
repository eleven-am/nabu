package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type categoryFixture struct {
	env       *storetest.Env
	owner     storetest.TestUser
	accountID golem.UUID
}

func newCategoryFixture(t *testing.T, env *storetest.Env, username string) categoryFixture {
	t.Helper()
	ctx := context.Background()
	owner := env.AddUser(t, username, store.RoleMember)
	ensureCategories(t, env, owner)
	session, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("session-"+username),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key-"+username),
		store.Accounts.ExternalID.Create("ext-"+username), store.Accounts.IBAN.Create("FR76"+username), store.Accounts.Name.Create("Checking"),
		store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	return categoryFixture{env: env, owner: owner, accountID: accountID}
}

func ensureCategories(t *testing.T, env *storetest.Env, user storetest.TestUser) {
	t.Helper()
	err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.EnsureBuiltinCategories(context.Background(), tx, user.ID)
	})
	if err != nil {
		t.Fatalf("ensure built-in categories for %s: %v", user.Username, err)
	}
}

func (f categoryFixture) caller(t *testing.T) *store.Caller[store.Principal] {
	t.Helper()
	return f.env.Caller(t, f.owner, store.ScopeReadWrite)
}

func (f categoryFixture) categoryID(t *testing.T, name string) golem.UUID {
	t.Helper()
	rows, err := f.caller(t).Categories.FindMany(context.Background(),
		store.Categories.Where(store.Categories.Name.Eq(name)), store.Categories.Select(store.Categories.ID))
	if err != nil || len(rows) != 1 {
		t.Fatalf("find category %q: %d rows, error %v", name, len(rows), err)
	}
	id, _ := golem.Value(rows[0], store.Categories.ID).Get()
	return id
}

func (f categoryFixture) categoryNames(t *testing.T) map[golem.UUID]string {
	t.Helper()
	rows, err := f.caller(t).Categories.FindMany(context.Background(),
		store.Categories.Where(golem.All[store.Category]()), store.Categories.Select(store.Categories.ID, store.Categories.Name))
	if err != nil {
		t.Fatalf("list categories: %v", err)
	}
	names := map[golem.UUID]string{}
	for _, row := range rows {
		id, _ := golem.Value(row, store.Categories.ID).Get()
		names[id], _ = golem.Value(row, store.Categories.Name).Get()
	}
	return names
}

func (f categoryFixture) createCategory(t *testing.T, name string) golem.UUID {
	t.Helper()
	row, err := store.Mutate(context.Background(), f.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: name, Color: store.ColorAsh})
	if err != nil {
		t.Fatalf("create category %q: %v", name, err)
	}
	id, _ := golem.Value(row, store.Categories.ID).Get()
	return id
}

const (
	groceryStoreCode = "5411"
	railwayCode      = "4112"
)

func chosenCategory(id golem.UUID) golem.Null[golem.UUID] {
	return golem.Null[golem.UUID]{Value: id, Valid: true}
}

func payeeScope(payeeKey string) store.CategoryScopeInput {
	return store.CategoryScopeInput{PayeeKey: golem.InputValueOf(payeeKey)}
}

func eventScope(eventID golem.UUID) store.CategoryScopeInput {
	return store.CategoryScopeInput{EventID: golem.InputValueOf(eventID)}
}

func (f categoryFixture) spend(t *testing.T, entryReference, payee string) golem.UUID {
	t.Helper()
	return f.receive(t, ledgerLine(entryReference, "2026-12-01", "10.00", "DBIT", payee, payee))
}

func (f categoryFixture) cardSpend(t *testing.T, entryReference, payee, merchantCategoryCode string) golem.UUID {
	t.Helper()
	line := ledgerLine(entryReference, "2026-12-01", "10.00", "DBIT", payee, payee)
	line.MerchantCategoryCode = merchantCategoryCode
	return f.receive(t, line)
}

func (f categoryFixture) clearCategoryReason(t *testing.T, eventID, staleCategory golem.UUID) {
	t.Helper()
	updated, err := f.env.System.Events.UpdateMany(context.Background(), store.Events.ID.Eq(eventID),
		store.Events.UpdateMany(store.Events.CategoryReason.Set(store.CategoryReasonNone), store.Events.CategoryID.Set(staleCategory)))
	if err != nil || updated != 1 {
		t.Fatalf("clear the category reason of %s: updated %d, err %v", eventID, updated, err)
	}
}

func (f categoryFixture) receive(t *testing.T, lines ...enablebanking.TransactionEntry) golem.UUID {
	t.Helper()
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: f.env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), f.env.System, f.owner.ID, f.accountID, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	f.regroup(t)
	return f.eventOfLine(t, lines[len(lines)-1].EntryReference)
}

func (f categoryFixture) regroup(t *testing.T) {
	t.Helper()
	if _, err := store.RegroupLedger(context.Background(), f.env.System, f.owner.ID); err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}
}

func (f categoryFixture) eventOfLine(t *testing.T, entryReference string) golem.UUID {
	t.Helper()
	rows, err := f.env.System.Records.FindMany(context.Background(),
		store.Records.Where(golem.And(store.Records.UserID.Eq(f.owner.ID), store.Records.EntryReference.Eq(entryReference))),
		store.Records.Select(store.Records.EventID))
	if err != nil || len(rows) != 1 {
		t.Fatalf("find line %s: %d rows, %v", entryReference, len(rows), err)
	}
	eventID, linked := golem.Value(rows[0], store.Records.EventID).Get()
	if !linked {
		t.Fatalf("line %s belongs to no event", entryReference)
	}
	return eventID
}

func (f categoryFixture) eventLabel(t *testing.T, eventID golem.UUID) string {
	t.Helper()
	row, err := f.env.System.Events.FindUnique(context.Background(), store.Events.ByID.Value(eventID),
		store.Events.Select(store.Events.CategoryID, store.Events.CategoryReason))
	if err != nil {
		t.Fatalf("read event: %v", err)
	}
	reason, _ := golem.Value(row, store.Events.CategoryReason).Get()
	name := "-"
	if categoryID, categorised := golem.Value(row, store.Events.CategoryID).Get(); categorised {
		name = f.categoryNames(t)[categoryID]
	}
	return name + "/" + string(reason)
}

func (f categoryFixture) assignPayee(t *testing.T, payeeKey string, categoryID golem.UUID) error {
	t.Helper()
	_, err := store.Mutate(context.Background(), f.caller(t), store.AssignCategory,
		store.AssignCategoryArgs{Scope: payeeScope(payeeKey), CategoryID: golem.InputValueOf(categoryID)})
	return err
}

func (f categoryFixture) assignEvent(t *testing.T, eventID golem.UUID, chosen golem.Null[golem.UUID]) error {
	t.Helper()
	args := store.AssignCategoryArgs{Scope: eventScope(eventID)}
	if chosen.Valid {
		args.CategoryID = golem.InputValueOf(chosen.Value)
	}
	_, err := store.Mutate(context.Background(), f.caller(t), store.AssignCategory, args)
	return err
}

func (f categoryFixture) reset(t *testing.T, scope store.CategoryScopeInput) error {
	t.Helper()
	_, err := store.Mutate(context.Background(), f.caller(t), store.ResetCategory, store.ResetCategoryArgs{Scope: scope})
	return err
}

func (f categoryFixture) payeeCategory(t *testing.T, payeeKey string) golem.Null[golem.UUID] {
	t.Helper()
	rows, err := f.env.System.PayeeRules.FindMany(context.Background(),
		store.PayeeRules.Where(golem.And(store.PayeeRules.UserID.Eq(f.owner.ID), store.PayeeRules.PayeeKey.Eq(payeeKey))),
		store.PayeeRules.Select(store.PayeeRules.CategoryID))
	if err != nil {
		t.Fatalf("read payee rule: %v", err)
	}
	var category golem.Null[golem.UUID]
	if len(rows) == 1 {
		category.Value, category.Valid = golem.Value(rows[0], store.PayeeRules.CategoryID).Get()
	}
	return category
}

func TestEnsureBuiltinCategoriesCreatesTheCatalogueOncePerUser(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	ensureCategories(t, env, alice.owner)

	names := alice.categoryNames(t)
	if len(names) != len(categories.Categories()) {
		t.Fatalf("user has %d categories after two ensures, want %d", len(names), len(categories.Categories()))
	}
	bob := categoryFixture{env: env, owner: env.AddUser(t, "bob", store.RoleMember)}
	if got := len(bob.categoryNames(t)); got != 0 {
		t.Fatalf("a user who never ensured has %d categories, want 0", got)
	}
}

func TestEnsureBuiltinCategoriesDoesNotRecreateADeletedBuiltin(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	dining := alice.categoryID(t, "Dining")

	if _, err := store.Mutate(context.Background(), alice.caller(t), store.DeleteCategory, store.DeleteCategoryArgs{ID: dining}); err != nil {
		t.Fatalf("delete built-in category: %v", err)
	}
	ensureCategories(t, env, alice.owner)

	for _, name := range alice.categoryNames(t) {
		if name == "Dining" {
			t.Fatal("a deleted built-in category was recreated")
		}
	}
}

func TestCreateCategoryValidatesTheNameCaseInsensitively(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	cases := []struct {
		name   string
		input  string
		reason golem.Reason
	}{
		{"an empty name", "   ", "INVALID_CATEGORY_NAME"},
		{"a name longer than 60 characters", strings.Repeat("x", 61), "INVALID_CATEGORY_NAME"},
		{"a built-in name in other case", "gROCERIES", "CATEGORY_NAME_TAKEN"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Mutate(context.Background(), alice.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: tc.input, Color: store.ColorAsh})
			if !errors.Is(err, tc.reason) {
				t.Fatalf("error = %v, want reason %s", err, tc.reason)
			}
		})
	}
	row, err := store.Mutate(context.Background(), alice.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: "  Pets  ", Color: store.ColorAsh})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	if name, _ := golem.Value(row, store.Categories.Name).Get(); name != "Pets" {
		t.Fatalf("created name = %q, want it trimmed to Pets", name)
	}
	if _, err := store.Mutate(context.Background(), alice.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: "pets", Color: store.ColorSand}); !errors.Is(err, golem.Reason("CATEGORY_NAME_TAKEN")) {
		t.Fatalf("duplicate of a custom category: error = %v, want CATEGORY_NAME_TAKEN", err)
	}
}

func TestCategoryWritesAreRefusedForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	reader := env.Caller(t, alice.owner, store.ScopeRead)
	groceries := alice.categoryID(t, "Groceries")
	ctx := context.Background()

	attempts := map[string]error{}
	_, attempts["create"] = store.Mutate(ctx, reader, store.CreateCategory, store.CreateCategoryArgs{Name: "Pets", Color: store.ColorAsh})
	_, attempts["update"] = store.Mutate(ctx, reader, store.UpdateCategory, store.UpdateCategoryArgs{ID: groceries, Name: golem.InputValueOf("Food")})
	_, attempts["delete"] = store.Mutate(ctx, reader, store.DeleteCategory, store.DeleteCategoryArgs{ID: groceries})
	_, attempts["assign"] = store.Mutate(ctx, reader, store.AssignCategory, store.AssignCategoryArgs{Scope: payeeScope("shop"), CategoryID: golem.InputValueOf(groceries)})
	_, attempts["reset"] = store.Mutate(ctx, reader, store.ResetCategory, store.ResetCategoryArgs{Scope: payeeScope("shop")})
	for operation, err := range attempts {
		if !errors.Is(err, golem.CodeForbidden) {
			t.Errorf("%s with a read credential: error = %v, want FORBIDDEN", operation, err)
		}
	}
	if alice.payeeCategory(t, "shop").Valid {
		t.Error("a read credential left a payee rule behind")
	}
}

func TestUsersMayUseTheSameCategoryNameIndependently(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")

	alice.createCategory(t, "Pets")
	bob.createCategory(t, "Pets")
}

func TestUpdateCategoryRenamesRecolorsAndRefusesDuplicates(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	groceries := alice.categoryID(t, "Groceries")
	ctx := context.Background()

	row, err := store.Mutate(ctx, alice.caller(t), store.UpdateCategory, store.UpdateCategoryArgs{
		ID: groceries, Name: golem.InputValueOf(" Food "), Color: golem.InputValueOf(store.ColorInk)})
	if err != nil {
		t.Fatalf("update category: %v", err)
	}
	name, _ := golem.Value(row, store.Categories.Name).Get()
	color, _ := golem.Value(row, store.Categories.Color).Get()
	if name != "Food" || color != store.ColorInk {
		t.Fatalf("updated to %q/%s, want Food/ink", name, color)
	}
	if _, err := store.Mutate(ctx, alice.caller(t), store.UpdateCategory, store.UpdateCategoryArgs{ID: groceries, Name: golem.InputValueOf("DINING")}); !errors.Is(err, golem.Reason("CATEGORY_NAME_TAKEN")) {
		t.Fatalf("rename onto another category: error = %v, want CATEGORY_NAME_TAKEN", err)
	}
	if _, err := store.Mutate(ctx, alice.caller(t), store.UpdateCategory, store.UpdateCategoryArgs{ID: groceries, Name: golem.InputValueOf("FOOD")}); err != nil {
		t.Fatalf("renaming a category to its own name in other case: %v", err)
	}
	unchanged, err := store.Mutate(ctx, alice.caller(t), store.UpdateCategory, store.UpdateCategoryArgs{ID: groceries})
	if err != nil {
		t.Fatalf("update with no change: %v", err)
	}
	if kept, _ := golem.Value(unchanged, store.Categories.Name).Get(); kept != "FOOD" {
		t.Fatalf("no-op update changed the name to %q", kept)
	}
}

func TestUpdateAndDeleteRefuseAnotherUsersCategory(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	aliceGroceries := alice.categoryID(t, "Groceries")
	ctx := context.Background()

	if _, err := store.Mutate(ctx, bob.caller(t), store.UpdateCategory, store.UpdateCategoryArgs{ID: aliceGroceries, Name: golem.InputValueOf("Stolen")}); !errors.Is(err, golem.CodeNotFound) {
		t.Errorf("update of another user's category: error = %v, want NOT_FOUND", err)
	}
	if _, err := store.Mutate(ctx, bob.caller(t), store.DeleteCategory, store.DeleteCategoryArgs{ID: aliceGroceries}); !errors.Is(err, golem.CodeNotFound) {
		t.Errorf("delete of another user's category: error = %v, want NOT_FOUND", err)
	}
	if got := alice.categoryNames(t)[aliceGroceries]; got != "Groceries" {
		t.Errorf("alice's category is now %q, want it untouched", got)
	}
}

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

func TestDeleteCategoryRederivesRuledEventsAndClearsChosenOnes(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	ruled := alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)
	chosen := alice.spend(t, "PET", "Petshop")
	if err := alice.assignPayee(t, "carrefour", pets); err != nil {
		t.Fatal(err)
	}
	if err := alice.assignEvent(t, chosen, chosenCategory(pets)); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Mutate(context.Background(), alice.caller(t), store.DeleteCategory, store.DeleteCategoryArgs{ID: pets}); err != nil {
		t.Fatalf("delete category: %v", err)
	}

	if got := alice.eventLabel(t, ruled); got != "Groceries/card_category" {
		t.Errorf("event of a dropped payee rule = %s, want it re-derived to Groceries", got)
	}
	if got := alice.eventLabel(t, chosen); got != "-/none" {
		t.Errorf("event filed by hand under the deleted category = %s, want it automatic again", got)
	}
	if alice.payeeCategory(t, "carrefour").Valid {
		t.Error("the payee rule still names the deleted category")
	}
}

func TestDeletingABuiltinCategoryStopsItBeingUsed(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	event := alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)
	if got := alice.eventLabel(t, event); got != "Groceries/card_category" {
		t.Fatalf("before deletion = %s, want Groceries/card_category", got)
	}

	if _, err := store.Mutate(context.Background(), alice.caller(t), store.DeleteCategory, store.DeleteCategoryArgs{ID: alice.categoryID(t, "Groceries")}); err != nil {
		t.Fatalf("delete built-in category: %v", err)
	}
	alice.regroup(t)

	if got := alice.eventLabel(t, event); got != "-/none" {
		t.Errorf("after deletion = %s, want -/none", got)
	}
}

func TestTheStartupRegroupReDecidesEventsWhoseCategoryReasonWasCleared(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	groceries := alice.cardSpend(t, "CARREFOUR", "Carrefour", groceryStoreCode)
	streaming := alice.spend(t, "NETFLIX", "Netflix")
	alice.clearCategoryReason(t, groceries, alice.categoryID(t, "Groceries"))
	alice.clearCategoryReason(t, streaming, alice.categoryID(t, "Subscriptions"))

	if _, _, err := store.RegroupEveryUser(context.Background(), env.System); err != nil {
		t.Fatalf("regroup every user: %v", err)
	}

	if got := alice.eventLabel(t, groceries); got != "Groceries/card_category" {
		t.Errorf("event with a card code = %s, want Groceries/card_category", got)
	}
	if got := alice.eventLabel(t, streaming); got != "-/none" {
		t.Errorf("event known only by its name = %s, want -/none", got)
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

func TestAssignPayeeFilesMoreEventsThanOneTransactionMayTouch(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	const events = 450
	lines := make([]enablebanking.TransactionEntry, events)
	for i := range lines {
		lines[i] = ledgerLine(fmt.Sprintf("BULK-%d", i), "2026-12-01", "10.00", "DBIT", "Petshop", fmt.Sprintf("Petshop %d", i))
	}
	alice.receive(t, lines...)

	if err := alice.assignPayee(t, "petshop", pets); err != nil {
		t.Fatalf("assign payee over %d events: %v", events, err)
	}

	filed, err := env.System.Events.Count(context.Background(), store.Events.Where(
		golem.And(store.Events.UserID.Eq(alice.owner.ID), store.Events.PayeeKey.Eq("petshop"), store.Events.CategoryID.Eq(pets))))
	if err != nil || filed != events {
		t.Fatalf("%d events carry the payee's category, error %v; want %d", filed, err, events)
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

func blockCategoryDeletes(t *testing.T, env *storetest.Env) {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+env.DatabasePath)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`CREATE TRIGGER "block_category_delete" BEFORE DELETE ON "categories" BEGIN SELECT RAISE(ABORT, 'category delete blocked'); END`); err != nil {
		t.Fatalf("block category deletes: %v", err)
	}
}

func TestAFailedBuiltinDeleteLeavesTheBuiltinNotRetired(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	groceries := alice.categoryID(t, "Groceries")
	blockCategoryDeletes(t, env)

	if _, err := store.Mutate(context.Background(), alice.caller(t), store.DeleteCategory, store.DeleteCategoryArgs{ID: groceries}); err == nil {
		t.Fatal("delete category succeeded although the delete was blocked")
	}

	retired, err := env.System.DeletedBuiltinCategories.Count(context.Background(),
		store.DeletedBuiltinCategories.Where(store.DeletedBuiltinCategories.UserID.Eq(alice.owner.ID)))
	if err != nil {
		t.Fatalf("count retired built-ins: %v", err)
	}
	if retired != 0 {
		t.Fatalf("%d built-ins retired by a delete that failed, want none", retired)
	}
	if _, kept := alice.categoryNames(t)[groceries]; !kept {
		t.Fatal("the category is gone although its delete failed")
	}
}

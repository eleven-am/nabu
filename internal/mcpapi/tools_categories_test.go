package mcpapi_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type categoryList struct {
	Categories []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Color      string `json:"color"`
		BuiltinKey string `json:"builtin_key"`
	} `json:"categories"`
}

func seedCategories(t *testing.T, env *storetest.Env, user storetest.TestUser) {
	t.Helper()
	err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.EnsureBuiltinCategories(context.Background(), tx, user.ID)
	})
	if err != nil {
		t.Fatalf("seed categories for %s: %v", user.Username, err)
	}
}

func categoryIDByName(t *testing.T, c *client, name string) string {
	t.Helper()
	var list categoryList
	c.succeed(t, "list_categories", nil, &list)
	for _, category := range list.Categories {
		if category.Name == name {
			return category.ID
		}
	}
	t.Fatalf("no category named %q in %+v", name, list)
	return ""
}

func transactionsOn(t *testing.T, c *client, extra map[string]any) transactionPage {
	t.Helper()
	arguments := map[string]any{"from": "2026-11-01", "to": "2026-11-30"}
	for key, value := range extra {
		arguments[key] = value
	}
	var page transactionPage
	c.succeed(t, "list_transactions", arguments, &page)
	return page
}

func TestListCategoriesReturnsOnlyTheCallersCategories(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedCategories(t, env, alice)
	c := connect(t, env, alice, store.ScopeReadWrite)
	c.succeed(t, "create_category", map[string]any{"name": "Pets", "color": "ash"}, &struct{}{})
	bobClient := connect(t, env, bob, store.ScopeRead)

	var mine, theirs categoryList
	c.succeed(t, "list_categories", nil, &mine)
	bobClient.succeed(t, "list_categories", nil, &theirs)

	if len(mine.Categories) != 21 || len(theirs.Categories) != 0 {
		t.Fatalf("alice sees %d categories and bob %d, want 21 and 0", len(mine.Categories), len(theirs.Categories))
	}
}

func TestCategoryWriteToolsNameTheNeededScopeForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	seedLedger(t, env, alice, "Checking").payTo(t, env, "SHOP", "Shop")
	c := connect(t, env, alice, store.ScopeRead)
	id := categoryIDByName(t, c, "Groceries")

	for _, tool := range []struct {
		name      string
		arguments map[string]any
	}{
		{"create_category", map[string]any{"name": "Pets", "color": "ash"}},
		{"update_category", map[string]any{"id": id, "name": "Food"}},
		{"delete_category", map[string]any{"id": id}},
		{"assign_category", map[string]any{"payee": "Shop", "category_id": id}},
		{"reset_category", map[string]any{"payee": "Shop"}},
	} {
		t.Run(tool.name, func(t *testing.T) {
			if text := c.refused(t, tool.name, tool.arguments); !strings.Contains(text, "read_write") {
				t.Fatalf("refusal %q does not name the needed read_write scope", text)
			}
		})
	}
}

func payeeCategory(t *testing.T, env *storetest.Env, user storetest.TestUser, payeeKey string) string {
	t.Helper()
	rows, err := env.System.PayeeRules.FindMany(context.Background(),
		store.PayeeRules.Where(golem.And(store.PayeeRules.UserID.Eq(user.ID), store.PayeeRules.PayeeKey.Eq(payeeKey))),
		store.PayeeRules.Select(store.PayeeRules.CategoryID))
	if err != nil {
		t.Fatalf("read payee rule: %v", err)
	}
	if len(rows) == 0 {
		return ""
	}
	categoryID, _ := golem.Value(rows[0], store.PayeeRules.CategoryID).Get()
	if categoryID == (golem.UUID{}) {
		return ""
	}
	return categoryID.String()
}

func (l ledger) payTo(t *testing.T, env *storetest.Env, entryReference, payee string) {
	t.Helper()
	l.post(t, env, booking{external: entryReference, date: "2026-11-01", amount: "5.00", direction: store.DirectionDebit, merchant: payee})
}

func TestAssignAndResetCategoryFileAndUnfileAPayee(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	l := seedLedger(t, env, alice, "Checking")
	l.payTo(t, env, "PET", "Pet Shop")
	l.payTo(t, env, "STAR", "STAR LONDON")
	if _, err := env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(alice.ID), store.PayeeIdentities.PayeeKey.Create("starlondon"),
		store.PayeeIdentities.DisplayName.Create("Starbucks"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByDescriptor),
		store.PayeeIdentities.Domain.Create(""))); err != nil {
		t.Fatal(err)
	}
	c := connect(t, env, alice, store.ScopeReadWrite)
	var created struct {
		Category struct {
			ID string `json:"id"`
		} `json:"category"`
	}
	c.succeed(t, "create_category", map[string]any{"name": "Pets", "color": "ash"}, &created)

	c.succeed(t, "assign_category", map[string]any{"payee": "Pet Shop", "category_id": created.Category.ID}, &struct{}{})
	if got := payeeCategory(t, env, alice, "petshop"); got != created.Category.ID {
		t.Fatalf("after assign the payee is filed under %q, want Pets", got)
	}

	c.succeed(t, "reset_category", map[string]any{"payee": "Pet Shop"}, &struct{}{})
	if got := payeeCategory(t, env, alice, "petshop"); got != "" {
		t.Fatalf("after reset the payee is filed under %q, want nothing", got)
	}

	c.succeed(t, "assign_category", map[string]any{"payee": "starbucks", "category_id": created.Category.ID}, &struct{}{})
	if got := payeeCategory(t, env, alice, "starlondon"); got != created.Category.ID {
		t.Fatalf("assigning by the payee's display name filed %q, want the payee behind that name", got)
	}
	if text := c.refused(t, "assign_category", map[string]any{"payee": "Nobody Ever Paid", "category_id": created.Category.ID}); !strings.Contains(text, "no payment goes to this payee") {
		t.Fatalf("refusal %q does not say no payment goes to the payee", text)
	}
}

func eventOf(t *testing.T, page transactionPage, payeeKey string) string {
	t.Helper()
	for _, entry := range page.Transactions {
		if entry.PayeeKey == payeeKey {
			return entry.EventID
		}
	}
	t.Fatalf("no event for payee %q in %+v", payeeKey, page.Transactions)
	return ""
}

func TestListTransactionsFiltersByCategoryAndShowsItsName(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "5.00", direction: store.DirectionDebit, merchant: "carrefour"})
	l.post(t, env, booking{external: "t2", date: "2026-11-02", amount: "6.00", direction: store.DirectionDebit, merchant: "sncf"})
	c := connect(t, env, alice, store.ScopeReadWrite)
	groceries := categoryIDByName(t, c, "Groceries")
	carrefour := eventOf(t, transactionsOn(t, c, nil), "carrefour")
	c.succeed(t, "assign_category", map[string]any{"event_id": carrefour, "category_id": groceries}, &struct{}{})

	filtered := transactionsOn(t, c, map[string]any{"category_id": groceries})

	if len(filtered.Transactions) != 1 || filtered.Transactions[0].EventID != carrefour || filtered.Transactions[0].Category != "Groceries" {
		t.Fatalf("category filter = %+v, want only the carrefour event named Groceries", filtered.Transactions)
	}
	if text := c.refused(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30", "category_id": "not-an-id"}); !strings.Contains(text, "category_id") {
		t.Fatalf("error %q should name the category_id argument", text)
	}
}

func TestResetCategoryOfAnEventLeavesItUncategorised(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "5.00", direction: store.DirectionDebit, merchant: "zorbo"})
	c := connect(t, env, alice, store.ScopeReadWrite)
	groceries := categoryIDByName(t, c, "Groceries")
	event := eventOf(t, transactionsOn(t, c, nil), "zorbo")
	c.succeed(t, "assign_category", map[string]any{"event_id": event, "category_id": groceries}, &struct{}{})
	if filed := transactionsOn(t, c, nil); filed.Transactions[0].CategoryID != groceries {
		t.Fatalf("after assign the event is %+v, want Groceries", filed.Transactions)
	}
	c.succeed(t, "reset_category", map[string]any{"event_id": event}, &struct{}{})

	after := transactionsOn(t, c, nil)

	if len(after.Transactions) != 1 || after.Transactions[0].CategoryID != "" {
		t.Fatalf("after reset the event is %+v, want it uncategorised", after.Transactions)
	}
}

func TestListTransactionsKeepsTheNextRowWhenTheCursorRowLeavesTheCategory(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	l := seedLedger(t, env, alice, "Checking")
	merchants := []string{"one", "two", "three", "four"}
	for day, merchant := range merchants {
		l.post(t, env, booking{external: merchant, date: fmt.Sprintf("2026-11-0%d", day+1), amount: "1.00", direction: store.DirectionDebit, merchant: merchant})
	}
	c := connect(t, env, alice, store.ScopeReadWrite)
	groceries := categoryIDByName(t, c, "Groceries")
	all := transactionsOn(t, c, nil)
	for _, merchant := range merchants {
		c.succeed(t, "assign_category", map[string]any{"event_id": eventOf(t, all, merchant), "category_id": groceries}, &struct{}{})
	}
	boundary := eventOf(t, all, "three")
	window := map[string]any{"category_id": groceries, "limit": 2}
	first := transactionsOn(t, c, window)
	if first.NextCursor == "" {
		t.Fatal("first page has no cursor")
	}
	c.succeed(t, "reset_category", map[string]any{"event_id": boundary}, &struct{}{})

	window["cursor"] = first.NextCursor
	second := transactionsOn(t, c, window)

	var found []string
	for _, entry := range second.Transactions {
		found = append(found, entry.PayeeKey)
	}
	if !slices.Equal(found, []string{"two", "one"}) {
		t.Fatalf("second page = %v, want two and one", found)
	}
}

func TestCategoryToolsRefuseBadScopesAndForeignCategories(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedCategories(t, env, alice)
	seedCategories(t, env, bob)
	aliceClient := connect(t, env, alice, store.ScopeReadWrite)
	bobClient := connect(t, env, bob, store.ScopeReadWrite)
	aliceGroceries := categoryIDByName(t, aliceClient, "Groceries")
	foreignRow := golem.UUID{7}.String()

	for name, arguments := range map[string]map[string]any{
		"no scope":                  {"category_id": aliceGroceries},
		"both scopes":               {"payee": "Shop", "event_id": foreignRow},
		"a payee with no letters":   {"payee": "***", "category_id": aliceGroceries},
		"an event id that is no id": {"event_id": "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			bobClient.refused(t, "assign_category", arguments)
		})
	}
	if text := bobClient.refused(t, "assign_category", map[string]any{"payee": "Shop", "category_id": aliceGroceries}); strings.Contains(text, aliceGroceries) {
		t.Fatalf("refusal %q leaks another user's category id", text)
	}
	if text := bobClient.refused(t, "create_category", map[string]any{"name": "Pets", "color": "nonsense"}); text == "internal error" {
		t.Fatalf("an invalid color gave %q, want a refusal that names the input", text)
	}
}

func TestListTransactionsContinuesAfterTheCursorEventIsRemoved(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	for day, merchant := range []string{"one", "two", "three"} {
		l.post(t, env, booking{external: merchant, date: fmt.Sprintf("2026-11-0%d", day+1), amount: "1.00", direction: store.DirectionDebit, merchant: merchant})
	}
	c := connect(t, env, alice, store.ScopeRead)
	first := transactionsOn(t, c, map[string]any{"limit": 2})
	removed, err := golem.ParseUUID(first.Transactions[1].EventID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.System.Events.Delete(context.Background(), store.Events.ByID.Value(removed)); err != nil {
		t.Fatalf("remove the cursor event: %v", err)
	}

	second := transactionsOn(t, c, map[string]any{"limit": 2, "cursor": first.NextCursor})

	if len(second.Transactions) != 1 || second.Transactions[0].PayeeKey != "one" {
		t.Fatalf("second page = %+v, want only one", second.Transactions)
	}
}

func TestAssignCategoryResolvesAPayeeNameThroughItsAlias(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	seedCategories(t, env, alice)
	l := seedLedger(t, env, alice, "Checking")
	l.payTo(t, env, "ONE", "Pet Shop")
	c := connect(t, env, alice, store.ScopeReadWrite)
	groceries := categoryIDByName(t, c, "Groceries")
	if _, err := env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(alice.ID), store.PayeeIdentities.PayeeKey.Create("oldshopkey"),
		store.PayeeIdentities.DisplayName.Create("Pets R Us"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
		store.PayeeIdentities.Domain.Create(""))); err != nil {
		t.Fatal(err)
	}
	if _, err := env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(alice.ID), store.PayeeRules.PayeeKey.Create("oldshopkey"), store.PayeeRules.SameAs.Create("petshop"))); err != nil {
		t.Fatal(err)
	}

	c.succeed(t, "assign_category", map[string]any{"payee": "Pets R Us", "category_id": groceries}, &struct{}{})

	if got := payeeCategory(t, env, alice, "petshop"); got != groceries {
		t.Fatalf("a name on an aliased key filed %q under petshop, want Groceries", got)
	}
}

func TestCategoryToolsNameTheirOwnInputsWhenTheScopeIsMissing(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	c := connect(t, env, alice, store.ScopeReadWrite)

	for _, tool := range []string{"assign_category", "reset_category"} {
		text := c.refused(t, tool, map[string]any{})

		if !strings.Contains(text, "scope needs exactly one of payee and event_id") {
			t.Errorf("%s refused with %q, want the MCP input names payee and event_id", tool, text)
		}
	}
}

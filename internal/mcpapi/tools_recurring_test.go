package mcpapi_test

import (
	"context"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type recurringCharges struct {
	Charges []recurringCharge `json:"charges"`
}

type recurringCharge struct {
	ID        string `json:"id"`
	PayeeKey  string `json:"payee_key"`
	Frequency string `json:"frequency"`
	Origin    string `json:"origin"`
	Status    string `json:"status"`
}

type markedCharge struct {
	Charge recurringCharge `json:"charge"`
}

func bookMonthly(t *testing.T, env *storetest.Env, l ledger, merchant, amount string, dates ...string) []string {
	t.Helper()
	for _, date := range dates {
		l.post(t, env, booking{external: merchant + date, date: date, amount: amount, direction: store.DirectionDebit, merchant: merchant})
	}
	var page transactionPage
	connect(t, env, l.owner, store.ScopeRead).succeed(t, "list_transactions", map[string]any{"from": "2026-01-01", "to": "2026-12-31", "payee": merchant}, &page)
	ids := make([]string, 0, len(page.Transactions))
	for i := len(page.Transactions) - 1; i >= 0; i-- {
		ids = append(ids, page.Transactions[i].EventID)
	}
	return ids
}

func reconcileFor(t *testing.T, env *storetest.Env, user storetest.TestUser) {
	t.Helper()
	err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.ReconcileRecurring(context.Background(), tx, user.ID)
	})
	if err != nil {
		t.Fatalf("reconcile recurring: %v", err)
	}
}

func TestRecurringChargesListsOnlyTheCallersActiveSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	bookMonthly(t, env, seedLedger(t, env, alice, "Alice checking"), "netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")
	bookMonthly(t, env, seedLedger(t, env, bob, "Bob checking"), "gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")
	reconcileFor(t, env, alice)
	reconcileFor(t, env, bob)

	var charges recurringCharges
	connect(t, env, alice, store.ScopeRead).succeed(t, "recurring_charges", nil, &charges)

	if len(charges.Charges) != 1 || charges.Charges[0].PayeeKey != "netflix" || charges.Charges[0].Status != "active" {
		t.Fatalf("charges = %+v, want only Alice's active netflix series", charges.Charges)
	}
}

func TestDismissedChargesLeaveTheListAndComeBackWhenRestored(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bookMonthly(t, env, seedLedger(t, env, alice, "Alice checking"), "netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")
	reconcileFor(t, env, alice)
	c := connect(t, env, alice, store.ScopeReadWrite)
	var listed recurringCharges
	c.succeed(t, "recurring_charges", nil, &listed)
	id := listed.Charges[0].ID

	var dismissed markedCharge
	c.succeed(t, "dismiss_recurring", map[string]any{"id": id}, &dismissed)
	var afterDismiss recurringCharges
	c.succeed(t, "recurring_charges", nil, &afterDismiss)
	var restored markedCharge
	c.succeed(t, "restore_recurring", map[string]any{"id": id}, &restored)
	var afterRestore recurringCharges
	c.succeed(t, "recurring_charges", nil, &afterRestore)

	if dismissed.Charge.Status != "dismissed" || len(afterDismiss.Charges) != 0 {
		t.Fatalf("dismissed = %+v, list = %+v, want it gone from the list", dismissed.Charge, afterDismiss.Charges)
	}
	if restored.Charge.Status != "active" || len(afterRestore.Charges) != 1 {
		t.Fatalf("restored = %+v, list = %+v, want it listed again", restored.Charge, afterRestore.Charges)
	}
}

func TestMarkRecurringCreatesAUserChargeWithTheChosenFrequency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ids := bookMonthly(t, env, seedLedger(t, env, alice, "Alice checking"), "rent", "850.00", "2026-10-01", "2026-11-01")

	var marked markedCharge
	connect(t, env, alice, store.ScopeReadWrite).succeed(t, "mark_recurring", map[string]any{"event_id": ids[0], "frequency": "quarterly"}, &marked)

	if marked.Charge.Origin != "user" || marked.Charge.Frequency != "quarterly" || marked.Charge.PayeeKey != "rent" {
		t.Fatalf("marked = %+v, want a quarterly user charge for rent", marked.Charge)
	}
}

func TestMarkRecurringRefusesAnUnknownFrequency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ids := bookMonthly(t, env, seedLedger(t, env, alice, "Alice checking"), "rent", "850.00", "2026-10-01")

	text := connect(t, env, alice, store.ScopeReadWrite).refused(t, "mark_recurring", map[string]any{"event_id": ids[0], "frequency": "fortnightly"})

	if !strings.Contains(text, "frequency must be monthly, quarterly or yearly") {
		t.Fatalf("refusal = %q, want the frequency vocabulary", text)
	}
}

func TestRecurringWriteToolsAreRefusedToReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	c := connect(t, env, alice, store.ScopeRead)

	arguments := map[string]map[string]any{
		"mark_recurring":    {"event_id": "00000000-0000-4000-8000-000000000001", "frequency": "monthly"},
		"dismiss_recurring": {"id": "00000000-0000-4000-8000-000000000001"},
		"restore_recurring": {"id": "00000000-0000-4000-8000-000000000001"},
	}
	for tool, input := range arguments {
		text := c.refused(t, tool, input)
		if !strings.Contains(text, "this credential has read scope; this tool needs read_write") {
			t.Errorf("%s refusal = %q, want the read_write refusal", tool, text)
		}
	}
}

func TestDismissingAnotherUsersChargeIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	bookMonthly(t, env, seedLedger(t, env, bob, "Bob checking"), "gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")
	reconcileFor(t, env, bob)
	var bobs recurringCharges
	connect(t, env, bob, store.ScopeRead).succeed(t, "recurring_charges", nil, &bobs)

	connect(t, env, alice, store.ScopeReadWrite).refused(t, "dismiss_recurring", map[string]any{"id": bobs.Charges[0].ID})

	var after recurringCharges
	connect(t, env, bob, store.ScopeRead).succeed(t, "recurring_charges", nil, &after)
	if len(after.Charges) != 1 {
		t.Fatalf("bob's charges = %+v, want his series untouched", after.Charges)
	}
}

func TestDismissedChargesCanBeListedByStatusToFindTheirIDForRestoring(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bookMonthly(t, env, seedLedger(t, env, alice, "Alice checking"), "netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")
	reconcileFor(t, env, alice)
	c := connect(t, env, alice, store.ScopeReadWrite)
	var active recurringCharges
	c.succeed(t, "recurring_charges", nil, &active)
	c.succeed(t, "dismiss_recurring", map[string]any{"id": active.Charges[0].ID}, &markedCharge{})

	var dismissed, stillActive recurringCharges
	c.succeed(t, "recurring_charges", map[string]any{"status": "dismissed"}, &dismissed)
	c.succeed(t, "recurring_charges", map[string]any{"status": "active"}, &stillActive)
	var restored markedCharge
	c.succeed(t, "restore_recurring", map[string]any{"id": dismissed.Charges[0].ID}, &restored)

	if len(dismissed.Charges) != 1 || dismissed.Charges[0].ID != active.Charges[0].ID || dismissed.Charges[0].Status != "dismissed" {
		t.Fatalf("dismissed list = %+v, want the dismissed netflix series", dismissed.Charges)
	}
	if len(stillActive.Charges) != 0 || restored.Charge.Status != "active" {
		t.Fatalf("active list = %+v, restored = %+v", stillActive.Charges, restored.Charge)
	}
	if text := c.refused(t, "recurring_charges", map[string]any{"status": "gone"}); !strings.Contains(text, "status must be active or dismissed") {
		t.Fatalf("unknown status refused with %q", text)
	}
}

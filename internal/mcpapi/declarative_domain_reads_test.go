package mcpapi_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredMonthlySummaryKeepsExactCallerTotals(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedLedger(t, env, alice, "Checking").post(t, env, booking{
		external: "alice-debit", date: "2026-11-03", amount: "148.21", direction: store.DirectionDebit, merchant: "Fixture utility",
	})
	seedLedger(t, env, bob, "Checking").post(t, env, booking{
		external: "bob-debit", date: "2026-11-03", amount: "27.30", direction: store.DirectionDebit, merchant: "Other fixture utility",
	})
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	args := map[string]any{"year": 2026, "month": 11}
	type total struct {
		Currency string
		Total    string
		Count    int
	}
	type summary struct {
		Year, Month int
		Entries     []struct {
			total
			Direction string
		}
	}
	var declared struct {
		summary
		Categories []struct {
			total
			Category *struct{ Name string }
		}
	}
	client := connectDeclaredMCP(t, env, principal)
	client.succeed(t, "monthly_summary", args, &declared)
	require.Equal(t, 2026, declared.Year)
	require.Equal(t, 11, declared.Month)
	require.Len(t, declared.Entries, 1)
	require.Equal(t, "DBIT", declared.Entries[0].Direction)
	require.Equal(t, "EUR", declared.Entries[0].Currency)
	require.Equal(t, 1, declared.Entries[0].Count)
	requireSameDecimal(t, "148.21", declared.Entries[0].Total)
	require.Len(t, declared.Categories, 1)
	require.Nil(t, declared.Categories[0].Category)
	requireSameDecimal(t, "148.21", declared.Categories[0].Total)
	require.True(t, client.call(t, "monthly_summary", map[string]any{"year": 2026, "month": 13}).failed)
}

func requireSameDecimal(t *testing.T, want, got string) {
	t.Helper()
	expected, ok := new(big.Rat).SetString(want)
	require.True(t, ok, "expected amount %q", want)
	actual, ok := new(big.Rat).SetString(got)
	require.True(t, ok, "declared amount %q", got)
	require.Zero(t, expected.Cmp(actual))
}

func TestDeclaredListTabsContinuesWithoutCrossingCallerBoundaries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	const pageSize = 100
	err := env.System.Transaction(t.Context(), func(tx *store.SystemTx[store.Principal]) error {
		for i := range pageSize + 1 {
			_, err := tx.Tabs.Create(t.Context(), store.Tabs.Create(
				store.Tabs.UserID.Create(alice.ID),
				store.Tabs.Name.Create(fmt.Sprintf("Fixture tab %03d", i)),
			))
			if err != nil {
				return err
			}
		}
		_, err := tx.Tabs.Create(t.Context(), store.Tabs.Create(store.Tabs.UserID.Create(bob.ID), store.Tabs.Name.Create("Other user's tab")))
		return err
	})
	require.NoError(t, err)
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	var first, last struct {
		Tabs []struct{ ID, Name string }
		Next *string `json:"next_cursor"`
	}
	client := connectDeclaredMCP(t, env, principal)
	client.succeed(t, "list_tabs", map[string]any{}, &first)
	require.Len(t, first.Tabs, pageSize)
	require.NotNil(t, first.Next)
	client.succeed(t, "list_tabs", map[string]any{"cursor": *first.Next}, &last)
	require.Nil(t, last.Next)
	all := append(first.Tabs, last.Tabs...)
	require.Len(t, all, pageSize+1)
	ids := make(map[string]bool)
	for _, tab := range all {
		require.Contains(t, tab.Name, "Fixture tab ")
		require.False(t, ids[tab.ID])
		ids[tab.ID] = true
	}
}

func TestDeclaredRecurringChargesAreCallerAndStatusScoped(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	for _, user := range []storetest.TestUser{alice, bob} {
		bookMonthly(t, env, seedLedger(t, env, user, "Checking"), user.Username+" fixture subscription", "7.01", "2026-09-05", "2026-10-05", "2026-11-05")
		reconcileFor(t, env, user)
	}
	principal := apiKeyPrincipal(t, env, alice, store.ScopeReadWrite)
	declared := connectDeclaredHandler(t, newFixtureWriteHandler(t, env), principal)
	var got recurringCharges
	declared.succeed(t, "recurring_charges", map[string]any{}, &got)
	require.Len(t, got.Charges, 1)
	requireCommittedWrite(t, declared, "dismiss_recurring", "dismiss", map[string]any{"id": got.Charges[0].ID})
	args := map[string]any{"status": "dismissed"}
	declared.succeed(t, "recurring_charges", args, &got)
	require.Len(t, got.Charges, 1)
	require.Equal(t, "dismissed", got.Charges[0].Status)
}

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

func bookMonthly(t *testing.T, env *storetest.Env, l ledger, merchant, amount string, dates ...string) []string {
	t.Helper()
	for _, date := range dates {
		l.post(t, env, booking{external: merchant + date, date: date, amount: amount, direction: store.DirectionDebit, merchant: merchant})
	}
	client := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, l.owner, store.ScopeRead))
	var page struct {
		Feed namedTransactionPage `json:"transaction_feed"`
	}
	client.succeed(t, "list_transactions", map[string]any{"from": "2026-01-01", "to": "2026-12-31", "payee": merchant}, &page)
	ids := make([]string, 0, len(page.Feed.Transactions))
	for i := len(page.Feed.Transactions) - 1; i >= 0; i-- {
		ids = append(ids, page.Feed.Transactions[i].EventID)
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

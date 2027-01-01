package mcpapi_test

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredMonthlySummaryMatchesLegacyTotals(t *testing.T) {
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
	var legacy struct {
		summary
		Categories []struct {
			total
			Category string
		}
	}
	var declared struct {
		summary
		Categories []struct {
			total
			Category *struct{ Name string }
		}
	}
	connectPrincipal(t, env, principal).succeed(t, "monthly_summary", args, &legacy)
	client := connectDeclaredMCP(t, env, principal)
	client.succeed(t, "monthly_summary", args, &declared)
	require.Equal(t, legacy.Year, declared.Year)
	require.Equal(t, legacy.Month, declared.Month)
	require.Len(t, legacy.Entries, 1)
	require.Len(t, declared.Entries, 1)
	require.Equal(t, legacy.Entries[0].Direction, declared.Entries[0].Direction)
	require.Equal(t, legacy.Entries[0].Currency, declared.Entries[0].Currency)
	require.Equal(t, 1, declared.Entries[0].Count)
	requireSameDecimal(t, legacy.Entries[0].Total, declared.Entries[0].Total)
	require.Len(t, legacy.Categories, 1)
	require.Len(t, declared.Categories, 1)
	require.Equal(t, "uncategorised", legacy.Categories[0].Category)
	require.Nil(t, declared.Categories[0].Category)
	requireSameDecimal(t, legacy.Categories[0].Total, declared.Categories[0].Total)
	require.True(t, client.call(t, "monthly_summary", map[string]any{"year": 2026, "month": 13}).failed)
}

func requireSameDecimal(t *testing.T, want, got string) {
	t.Helper()
	expected, ok := new(big.Rat).SetString(want)
	require.True(t, ok, "legacy amount %q", want)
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
	var want tabList
	connectPrincipal(t, env, principal).succeed(t, "list_tabs", nil, &want)
	require.Len(t, want.Tabs, pageSize+1)

	var first, last struct {
		tabList
		Next *string `json:"next_cursor"`
	}
	client := connectDeclaredMCP(t, env, principal)
	client.succeed(t, "list_tabs", map[string]any{}, &first)
	require.Len(t, first.Tabs, pageSize)
	require.NotNil(t, first.Next)
	client.succeed(t, "list_tabs", map[string]any{"cursor": *first.Next}, &last)
	require.Nil(t, last.Next)
	require.Equal(t, want.Tabs, append(first.Tabs, last.Tabs...))
}

func TestDeclaredRecurringChargesMatchLegacyByStatus(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	for _, user := range []storetest.TestUser{alice, bob} {
		bookMonthly(t, env, seedLedger(t, env, user, "Checking"), user.Username+" fixture subscription", "7.01", "2026-09-05", "2026-10-05", "2026-11-05")
		reconcileFor(t, env, user)
	}
	principal := apiKeyPrincipal(t, env, alice, store.ScopeReadWrite)
	legacy, declared := connectPrincipal(t, env, principal), connectDeclaredMCP(t, env, principal)
	var want, got recurringCharges
	legacy.succeed(t, "recurring_charges", nil, &want)
	declared.succeed(t, "recurring_charges", map[string]any{}, &got)
	require.Len(t, got.Charges, 1)
	require.Equal(t, want, got)
	legacy.succeed(t, "dismiss_recurring", map[string]any{"id": got.Charges[0].ID}, &markedCharge{})
	args := map[string]any{"status": "dismissed"}
	legacy.succeed(t, "recurring_charges", args, &want)
	declared.succeed(t, "recurring_charges", args, &got)
	require.Equal(t, want, got)
	require.Equal(t, "dismissed", got.Charges[0].Status)
}

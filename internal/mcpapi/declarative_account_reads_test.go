package mcpapi_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredAccountsAndBalanceHistoryUseCallerVisibleRows(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	account := seedLedger(t, env, alice, "Checking")
	other := seedLedger(t, env, bob, "Other checking")
	other.balance(t, env, "CLBD", "2026-11-01", "41.00")
	account.balance(t, env, "ITAV", "2026-10-25", "5.13")
	for i := range 21 {
		day := time.Date(2026, 11, i+1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		account.balance(t, env, "CLBD", day, "12.30")
	}
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	legacy, declared := connectPrincipal(t, env, principal), connectDeclaredMCP(t, env, principal)
	var want accountList
	var got struct {
		Accounts []struct {
			ID, Name       string
			Connection     struct{ Bank, State string }
			LatestBalances []struct {
				Type, Amount string
				AsOf         string `json:"as_of"`
			} `json:"latest_balances"`
		}
	}
	legacy.succeed(t, "list_accounts", nil, &want)
	declared.succeed(t, "list_accounts", map[string]any{}, &got)
	require.Len(t, want.Accounts, 1)
	require.Len(t, got.Accounts, 1)
	require.Equal(t, want.Accounts[0].ID, got.Accounts[0].ID)
	require.Equal(t, want.Accounts[0].Name, got.Accounts[0].Name)
	require.Equal(t, want.Accounts[0].Bank, got.Accounts[0].Connection.Bank)
	require.Equal(t, want.Accounts[0].ConnectionState, got.Accounts[0].Connection.State)
	require.Len(t, got.Accounts[0].LatestBalances, 2)
	require.Equal(t, "2026-11-21", got.Accounts[0].LatestBalances[0].AsOf)
	require.Equal(t, "ITAV", got.Accounts[0].LatestBalances[1].Type)
	require.Equal(t, "2026-10-25", got.Accounts[0].LatestBalances[1].AsOf)

	args := map[string]any{"account_id": account.accountID.String(), "from": "2026-11-01", "to": "2026-11-02"}
	var history struct{ Balances []struct{ Amount string } }
	declared.succeed(t, "get_balance_history", args, &history)
	require.Len(t, history.Balances, 2)
	requireSameDecimal(t, "12.30", history.Balances[0].Amount)
	args["account_id"] = other.accountID.String()
	declared.succeed(t, "get_balance_history", args, &history)
	require.Empty(t, history.Balances)
	args["account_id"], args["to"] = account.accountID.String(), "2028-01-01"
	require.True(t, declared.call(t, "get_balance_history", args).failed)
}

func TestDeclaredBankConnectionsShareTheGeneratedStanding(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedLedger(t, env, alice, "Checking")
	seedLedger(t, env, bob, "Other checking")
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	var want connectionList
	connectPrincipal(t, env, principal).succeed(t, "list_bank_connections", nil, &want)
	var got struct {
		Page struct {
			connectionList
			Next *string `json:"next_cursor"`
		} `json:"bank_connection_page"`
	}
	connectDeclaredMCP(t, env, principal).succeed(t, "list_bank_connections", map[string]any{}, &got)
	require.Equal(t, want, got.Page.connectionList)
	require.Len(t, got.Page.Connections, 1)
	require.Nil(t, got.Page.Next)
}

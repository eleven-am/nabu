package mcpapi_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredRecurringWritesKeepStoreSeriesRules(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	events := bookMonthly(t, env, seedLedger(t, env, alice, "Checking"), "Fixture subscription", "7.01", "2026-09-05", "2026-10-05", "2026-11-05")
	require.Len(t, events, 3)
	handler := newFixtureWriteHandler(t, env)
	owner := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	other := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, bob, store.ScopeReadWrite))
	mark := map[string]any{"event_id": events[0], "frequency": "monthly"}
	marked := declaredRecurringWrite(t, owner, "mark_recurring", "mark-fixture", mark)
	require.NotEmpty(t, marked.ID)
	require.Equal(t, "monthly", marked.Frequency)
	require.Equal(t, "user", marked.Origin)
	require.Equal(t, "active", marked.Status)

	args := map[string]any{"id": marked.ID}
	refused, err := callDeclaredWrite(t, other, "dismiss_recurring", "wrong-owner", args)
	require.NoError(t, err)
	require.True(t, refused.IsError)
	dismissed := declaredRecurringWrite(t, owner, "dismiss_recurring", "dismiss-fixture", args)
	require.Equal(t, marked.ID, dismissed.ID)
	require.Equal(t, "dismissed", dismissed.Status)
	restored := declaredRecurringWrite(t, owner, "restore_recurring", "restore-fixture", args)
	require.Equal(t, marked, restored)
}

func declaredRecurringWrite(t *testing.T, client *client, name, key string, args map[string]any) recurringCharge {
	t.Helper()
	result, err := callDeclaredWrite(t, client, name, key, args)
	require.NoError(t, err)
	require.False(t, result.IsError, "%+v", result.Content)
	data, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var output markedCharge
	require.NoError(t, json.Unmarshal(data, &output))
	return output.Charge
}

type markedCharge struct {
	Charge recurringCharge `json:"charge"`
}

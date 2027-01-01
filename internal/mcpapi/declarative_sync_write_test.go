package mcpapi_test

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredMCPRequestSyncQueuesOnlyACallerOwnedBank(t *testing.T) {
	env := storetest.New(t)
	env.ConfigureBanking(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	own := seedLedger(t, env, alice, "Alice checking")
	foreign := seedLedger(t, env, bob, "Bob checking")
	client := connectDeclaredHandler(t, newFixtureWriteHandler(t, env), apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	requireCommittedWrite(t, client, "request_sync", "sync-own", map[string]any{"bank_session_id": own.sessionID.String()})
	denied, err := callDeclaredWrite(t, client, "request_sync", "sync-foreign", map[string]any{"bank_session_id": foreign.sessionID.String()})
	require.NoError(t, err)
	require.True(t, denied.IsError)
	count, err := env.System.SyncRuns.Count(t.Context(), store.SyncRuns.Where(golem.All[store.SyncRun]()))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

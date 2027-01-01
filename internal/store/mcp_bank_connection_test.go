package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestMCPBankWorkerNeverRepeatsAnUncertainProviderAttempt(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	row, err := env.System.MCPBankRequests.Create(t.Context(), store.MCPBankRequests.Create(
		store.MCPBankRequests.UserID.Create(owner.ID), store.MCPBankRequests.Bank.Create("Fixture Bank"),
		store.MCPBankRequests.Country.Create("FR"), store.MCPBankRequests.State.Create("queued"),
		store.MCPBankRequests.SealedURL.Create([]byte{}),
		store.MCPBankRequests.ExpiresAt.Create(env.Clock.Now().AddDate(0, 0, 1)),
	), store.MCPBankRequests.Select(store.MCPBankRequests.ID))
	require.NoError(t, err)
	id, ok := golem.Value(row, store.MCPBankRequests.ID).Get()
	require.True(t, ok)
	work := store.MCPBankPayload{ID: id.String(), UserID: owner.ID.String()}
	calls := 0
	start := func(_ context.Context, principal store.Principal, args store.StartBankConnectionArgs) (store.BankAuthorization, error) {
		calls++
		require.Equal(t, owner.ID, principal.UserID)
		require.Equal(t, "Fixture Bank", args.AspspName)
		return store.BankAuthorization{}, errors.New("fixture response lost")
	}
	require.Error(t, store.RunMCPBankStart(t.Context(), env.System, env.Deps, work, start))
	require.NoError(t, store.RunMCPBankStart(t.Context(), env.System, env.Deps, work, start))
	require.Equal(t, 1, calls)
}

func TestMCPBankWorkerPersistsTheOwnerOnlyAuthorizationURL(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	other := env.AddUser(t, "bob", store.RoleMember)
	row, err := env.System.MCPBankRequests.Create(t.Context(), store.MCPBankRequests.Create(
		store.MCPBankRequests.UserID.Create(owner.ID), store.MCPBankRequests.Bank.Create("Fixture Bank"),
		store.MCPBankRequests.Country.Create("FR"), store.MCPBankRequests.State.Create("queued"),
		store.MCPBankRequests.SealedURL.Create([]byte{}),
		store.MCPBankRequests.ExpiresAt.Create(env.Clock.Now().AddDate(0, 0, 1)),
	), store.MCPBankRequests.Select(store.MCPBankRequests.ID))
	require.NoError(t, err)
	id, ok := golem.Value(row, store.MCPBankRequests.ID).Get()
	require.True(t, ok)
	work := store.MCPBankPayload{ID: id.String(), UserID: owner.ID.String()}
	const endpoint = "https://fixture-bank.test/authorize"
	err = store.RunMCPBankStart(t.Context(), env.System, env.Deps, work,
		func(context.Context, store.Principal, store.StartBankConnectionArgs) (store.BankAuthorization, error) {
			return store.BankAuthorization{AuthorizationURL: endpoint}, nil
		})
	require.NoError(t, err)
	lookup := store.MCPBankStatusArgs{RequestID: golem.InputValueOf(id)}
	view, err := store.Query(t.Context(), env.Caller(t, owner, store.ScopeReadWrite), store.MCPBankConnectionStatus, lookup)
	require.NoError(t, err)
	require.Equal(t, "ready", view.State)
	require.NotNil(t, view.AuthorizationURL)
	require.Equal(t, endpoint, *view.AuthorizationURL)
	_, err = store.Query(t.Context(), env.Caller(t, other, store.ScopeReadWrite), store.MCPBankConnectionStatus, lookup)
	require.Error(t, err)
	_, err = store.Query(t.Context(), env.Caller(t, owner, store.ScopeRead), store.MCPBankConnectionStatus, lookup)
	require.Error(t, err)
}

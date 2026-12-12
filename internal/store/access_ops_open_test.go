package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func idsOf[M any](t *testing.T, rows []golem.Row[M], id golem.ScalarColumn[M, golem.UUID]) []golem.UUID {
	t.Helper()
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		value, found := golem.Value(row, id).Get()
		require.True(t, found)
		ids[i] = value
	}
	return ids
}

func TestOpenInvitesLeaveOutRevokedUsedAndExpiredInvites(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	_, open := identityInvite(t, env, admin, 7)
	_, revoked := identityInvite(t, env, admin, 7)
	usedCode, _ := identityInvite(t, env, admin, 7)
	_, expiring := identityInvite(t, env, admin, 1)
	writer := env.Caller(t, admin, store.ScopeReadWrite)
	_, err := store.Mutate(context.Background(), writer, store.RevokeInvite, store.RevokeInviteArgs{ID: revoked})
	require.NoError(t, err)
	_, err = identitySignUp(env, t, "guest", usedCode)
	require.NoError(t, err)

	listed, err := store.EveryPage(context.Background(), env.Caller(t, admin, store.ScopeRead), store.OpenInvites, store.OpenInvitesArgs{})
	require.NoError(t, err)
	assert.ElementsMatch(t, []golem.UUID{open, expiring}, idsOf(t, listed, store.Invites.ID))

	env.Clock.Advance(2 * 24 * time.Hour)
	listed, err = store.EveryPage(context.Background(), env.Caller(t, admin, store.ScopeRead), store.OpenInvites, store.OpenInvitesArgs{})
	require.NoError(t, err)
	assert.Equal(t, []golem.UUID{open}, idsOf(t, listed, store.Invites.ID))
}

func TestActiveApiKeysLeaveOutRevokedKeys(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	kept := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "kept"})
	dropped := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "dropped"})
	droppedID, _ := golem.Value(dropped.ApiKey, store.ApiKeys.ID).Get()
	_, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.RevokeApiKey, store.RevokeApiKeyArgs{ID: droppedID})
	require.NoError(t, err)

	listed, err := store.EveryPage(context.Background(), env.Caller(t, owner, store.ScopeRead), store.ActiveApiKeys, store.ActiveApiKeysArgs{})

	require.NoError(t, err)
	keptID, _ := golem.Value(kept.ApiKey, store.ApiKeys.ID).Get()
	assert.Equal(t, []golem.UUID{keptID}, idsOf(t, listed, store.ApiKeys.ID))
}

func TestActiveOAuthGrantsLeaveOutRevokedGrants(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	grant := func(client string) golem.UUID {
		row, err := env.System.OAuthGrants.Create(context.Background(), store.OAuthGrants.Create(
			store.OAuthGrants.UserID.Create(owner.ID), store.OAuthGrants.ClientID.Create(client), store.OAuthGrants.ClientName.Create(client),
			store.OAuthGrants.Scope.Create(store.ScopeRead)), store.OAuthGrants.Select(store.OAuthGrants.ID))
		require.NoError(t, err)
		id, _ := golem.Value(row, store.OAuthGrants.ID).Get()
		return id
	}
	kept, dropped := grant("kept"), grant("dropped")
	_, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.RevokeOAuthGrant, store.RevokeOAuthGrantArgs{ID: dropped})
	require.NoError(t, err)

	listed, err := store.EveryPage(context.Background(), env.Caller(t, owner, store.ScopeRead), store.ActiveOAuthGrants, store.ActiveOAuthGrantsArgs{})

	require.NoError(t, err)
	assert.Equal(t, []golem.UUID{kept}, idsOf(t, listed, store.OAuthGrants.ID))
}

func TestInviteCodeFormatIsTheAlphabetInviteCodesAreDrawnFrom(t *testing.T) {
	env := storetest.New(t)

	format, err := store.Query(context.Background(), env.Anonymous(t), store.InviteCodeFormat, store.InviteCodeFormatArgs{})

	require.NoError(t, err)
	assert.Equal(t, store.InviteCodeFormatView{Alphabet: "ABCDEFGHJKMNPQRSTUVWXYZ", Length: 6, GroupLength: 3}, format)
	assert.NotContains(t, format.Alphabet, "2")
}

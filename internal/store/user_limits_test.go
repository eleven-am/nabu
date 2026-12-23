package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestStartBankConnectionIsRefusedDuringTheCooldownOfThePreviousAttempt(t *testing.T) {
	ctx := context.Background()
	f := newConnectionFixture(t)
	args := store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}
	_, err := store.Mutate(ctx, f.caller, store.StartBankConnection, args)
	require.NoError(t, err)

	_, err = store.Mutate(ctx, f.caller, store.StartBankConnection, args)

	identityRefusedWith(t, err, "BANK_CONNECTION_COOLDOWN")
	require.Len(t, f.env.Bank.Requests(ebfake.StartAuth), 1, "the bank provider was called again during the cooldown")
	require.Len(t, f.pendingStates(t), 1)
	f.env.Clock.Advance(store.BankConnectionCooldown)
	_, err = store.Mutate(ctx, f.caller, store.StartBankConnection, args)
	require.NoError(t, err, "the cooldown never ended")
}

func TestAFailedBankRequestDoesNotHoldTheCooldown(t *testing.T) {
	ctx := context.Background()
	f := newConnectionFixture(t)
	args := store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}
	f.env.Bank.Fail("/auth", ebfake.Fault{Status: 500, Body: "down"})
	_, err := store.Mutate(ctx, f.caller, store.StartBankConnection, args)
	require.Error(t, err)
	require.Empty(t, f.pendingStates(t), "a failed start left its pending connection behind")
	f.env.Bank.ClearFault("/auth")

	_, err = store.Mutate(ctx, f.caller, store.StartBankConnection, args)

	require.NoError(t, err, "an immediate retry after a failed start was refused")
}

func TestBankConnectionCooldownIsPerUser(t *testing.T) {
	ctx := context.Background()
	f := newConnectionFixture(t)
	args := store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}
	_, err := store.Mutate(ctx, f.caller, store.StartBankConnection, args)
	require.NoError(t, err)
	bob := f.env.AddUser(t, "bob", store.RoleMember)

	_, err = store.Mutate(ctx, f.env.Caller(t, bob, store.ScopeReadWrite), store.StartBankConnection, args)

	require.NoError(t, err)
}

func TestInvitesAreCappedPerAdminAndRevokingFreesASlot(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeReadWrite)
	var first golem.UUID
	for i := range store.MaxOpenInvites {
		created, err := store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: fmt.Sprintf("guest%d@example.test", i)})
		require.NoError(t, err)
		if i == 0 {
			first, _ = golem.Value(created.Invite, store.Invites.ID).Get()
		}
	}

	_, err := store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: "one-too-many@example.test"})

	identityRefusedWith(t, err, "INVITE_LIMIT_REACHED")
	_, err = store.Mutate(ctx, caller, store.RevokeInvite, store.RevokeInviteArgs{ID: first})
	require.NoError(t, err)
	_, err = store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: "after-revoke@example.test"})
	require.NoError(t, err, "revoking an invite did not free a slot")
}

func TestCategoriesAreCappedPerUser(t *testing.T) {
	ctx := context.Background()
	f := newCategoryFixture(t, storetest.New(t), "alice")
	existing := len(f.categoryNames(t))
	require.Less(t, existing, store.MaxCategories)
	for i := existing; i < store.MaxCategories; i++ {
		_, err := store.Mutate(ctx, f.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: fmt.Sprintf("Extra %d", i), Color: store.ColorOlive})
		require.NoError(t, err)
	}

	_, err := store.Mutate(ctx, f.caller(t), store.CreateCategory, store.CreateCategoryArgs{Name: "One too many", Color: store.ColorOlive})

	identityRefusedWith(t, err, "CATEGORY_LIMIT_REACHED")
	other := f.env.AddUser(t, "bob", store.RoleMember)
	_, err = store.Mutate(ctx, f.env.Caller(t, other, store.ScopeReadWrite), store.CreateCategory, store.CreateCategoryArgs{Name: "Fresh", Color: store.ColorOlive})
	require.NoError(t, err, "one user's categories counted against another")
}

func TestTabsAreCappedPerUser(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	for i := range store.MaxTabs {
		_, err := store.Mutate(ctx, caller, store.CreateTab, store.CreateTabArgs{Name: fmt.Sprintf("Trip %d", i)})
		require.NoError(t, err)
	}

	_, err := store.Mutate(ctx, caller, store.CreateTab, store.CreateTabArgs{Name: "One too many"})

	identityRefusedWith(t, err, "TAB_LIMIT_REACHED")
}

func apiKeyCaller(t *testing.T, env *storetest.Env, owner storetest.TestUser) *store.Caller[store.Principal] {
	t.Helper()
	key := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "agent", Scope: golem.InputValueOf(store.ScopeReadWrite)})
	principal, _, err := store.AuthenticateBearer(context.Background(), env.System, env.Deps, key.Key)
	require.NoError(t, err)
	caller, err := env.App.ForPrincipal(context.Background(), principal)
	require.NoError(t, err)
	return caller
}

func oauthCaller(t *testing.T, env *storetest.Env, owner storetest.TestUser) *store.Caller[store.Principal] {
	t.Helper()
	tokens := oauthIssued(t, env, oauthClient(t, env), owner, store.ScopeReadWrite)
	principal, _, err := oauthAuthenticate(env, tokens.AccessToken)
	require.NoError(t, err)
	caller, err := env.App.ForPrincipal(context.Background(), principal)
	require.NoError(t, err)
	return caller
}

func requireNotGranted(t *testing.T, err error, what string) {
	t.Helper()
	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("%s: error = %v, want FORBIDDEN", what, err)
	}
}

func TestMachineCredentialsCannotManageAccessBankCredentialsOrMail(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	callers := map[string]*store.Caller[store.Principal]{
		"api key": apiKeyCaller(t, env, admin),
		"oauth":   oauthCaller(t, env, admin),
	}
	for name, caller := range callers {
		_, err := store.Mutate(ctx, caller, store.CreateApiKey, store.CreateApiKeyArgs{Name: "minted"})
		requireNotGranted(t, err, name+" createApiKey")
		_, err = store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})
		requireNotGranted(t, err, name+" createInvite")
		_, err = store.Mutate(ctx, caller, store.SetBankingCredentials, store.SetBankingCredentialsArgs{AppID: "app", PrivateKeyPEM: "pem"})
		requireNotGranted(t, err, name+" setBankingCredentials")
		_, err = store.Mutate(ctx, caller, store.UpdateMailSettings, store.UpdateMailSettingsArgs{Host: "smtp.example.test", Port: 25, FromAddress: "nabu@example.test", Security: store.MailSecurityNone})
		requireNotGranted(t, err, name+" updateMailSettings")
		_, err = store.Mutate(ctx, caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: golem.InputValueOf("logo-key")})
		requireNotGranted(t, err, name+" updateLogoSettings")
		_, err = store.Mutate(ctx, caller, store.UpdateDescriptorSettings, store.UpdateDescriptorSettingsArgs{APIKey: golem.InputValueOf("descriptor-key")})
		requireNotGranted(t, err, name+" updateDescriptorSettings")
	}
}

func TestBrowserSessionStillManagesAccess(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	identityCreateKey(t, env, admin, store.CreateApiKeyArgs{Name: "minted"})
	identityInvite(t, env, admin)
}

func TestSetMyEmailIsRefusedWhenTheIdentityProviderOwnsTheAddress(t *testing.T) {
	env := externalEnv(t, externalAuth())
	owner := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")

	_, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.SetMyEmail, store.SetMyEmailArgs{Email: "changed@example.test"})

	requireNotGranted(t, err, "setMyEmail under a proxy")
	require.Equal(t, "owner@example.test", identityEmailOf(t, env, "owner"))
	require.Equal(t, config.AuthProxy, env.Deps.Auth.Mode)
}

func TestACancelledRequestStillReleasesTheFailedBankStart(t *testing.T) {
	f := newConnectionFixture(t)
	args := store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.env.Bank.Fail("/auth", ebfake.Fault{Status: 500, Body: "down"})
	f.env.Bank.OnCall(ebfake.StartAuth, cancel)
	_, err := store.Mutate(ctx, f.caller, store.StartBankConnection, args)
	require.Error(t, err)
	f.env.Bank.ClearFault("/auth")

	require.Empty(t, f.pendingStates(t), "a cancelled failed start left its pending connection behind")
	_, err = store.Mutate(context.Background(), f.caller, store.StartBankConnection, args)
	require.NoError(t, err, "the cooldown outlived a cancelled failed start")
}

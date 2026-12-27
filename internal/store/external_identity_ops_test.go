package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const externalIssuer = "https://idp.test/"

func externalAuth() config.Auth {
	return config.Auth{Mode: config.AuthProxy, AdminGroup: "nabu-admins", ReadScope: "nabu:read", WriteScope: "nabu:write"}
}

func externalEnv(t *testing.T, auth config.Auth) *storetest.Env {
	t.Helper()
	return storetest.New(t, storetest.WithAuth(auth))
}

func externalPerson(subject, email string) store.ExternalIdentity {
	return store.ExternalIdentity{Issuer: externalIssuer, Subject: subject, Email: email, EmailVerified: true, Name: "Ada Lovelace", BrowserSession: true}
}

func signInExternal(t *testing.T, env *storetest.Env, identity store.ExternalIdentity) (store.Principal, error) {
	t.Helper()
	return store.SignInExternal(context.Background(), env.System, env.Deps, identity, store.SurfaceAPI)
}

type externalRow struct {
	id      golem.UUID
	email   string
	hasMail bool
	role    store.Role
	issuer  string
	subject string
}

func externalRowOf(t *testing.T, env *storetest.Env, id golem.UUID) externalRow {
	t.Helper()
	row, err := env.System.Users.FindUnique(context.Background(), store.Users.ByID.Value(id),
		store.Users.Select(store.Users.ID, store.Users.Email, store.Users.Role, store.Users.ExternalIssuer, store.Users.ExternalSubject))
	require.NoError(t, err)
	found := externalRow{id: id}
	found.email, found.hasMail = golem.Value(row, store.Users.Email).Get()
	found.role, _ = golem.Value(row, store.Users.Role).Get()
	found.issuer, _ = golem.Value(row, store.Users.ExternalIssuer).Get()
	found.subject, _ = golem.Value(row, store.Users.ExternalSubject).Get()
	return found
}

func userCount(t *testing.T, env *storetest.Env) int64 {
	t.Helper()
	count, err := env.System.Users.Count(context.Background())
	require.NoError(t, err)
	return count
}

func TestAnAdmittedMachineCannotBeLinkedToANabuUser(t *testing.T) {
	auth := externalAuth()
	env := externalEnv(t, auth)
	identity := externalPerson("fixture-service", "service@example.test")
	identity.Machine = true

	principal, err := store.SignInAdmittedExternal(t.Context(), env.System, auth, identity, store.ScopeReadWrite)

	require.ErrorIs(t, err, store.ErrExternalAccessDenied)
	require.Empty(t, principal)
	require.Zero(t, userCount(t, env))
}

func TestANewExternalPersonCreatesAUserAndLaterSignInsReuseIt(t *testing.T) {
	env := externalEnv(t, externalAuth())

	first, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)
	second, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)

	require.Equal(t, first.UserID, second.UserID)
	require.EqualValues(t, 1, userCount(t, env))
	require.Equal(t, externalRow{id: first.UserID, email: "ada@example.test", hasMail: true, role: store.RoleMember, issuer: externalIssuer, subject: "sub-1"}, externalRowOf(t, env, first.UserID))
	require.Equal(t, store.CredentialExternal, first.Credential)
	require.True(t, first.Authenticated)
}

func TestAVerifiedEmailLinksTheExistingUser(t *testing.T) {
	env := externalEnv(t, externalAuth())
	existing := env.AddUserWithEmail(t, "ada", store.RoleMember, "ada@example.test")

	principal, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)
	again, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)

	require.Equal(t, existing.ID, principal.UserID)
	require.Equal(t, existing.ID, again.UserID)
	require.EqualValues(t, 1, userCount(t, env))
	linked := externalRowOf(t, env, existing.ID)
	require.Equal(t, externalIssuer, linked.issuer)
	require.Equal(t, "sub-1", linked.subject)
}

func TestAnUnverifiedEmailDoesNotLinkTheExistingUser(t *testing.T) {
	env := externalEnv(t, externalAuth())
	existing := env.AddUserWithEmail(t, "ada", store.RoleMember, "ada@example.test")
	stranger := externalPerson("sub-9", "ada@example.test")
	stranger.EmailVerified = false

	principal, err := signInExternal(t, env, stranger)

	require.NoError(t, err)
	require.NotEqual(t, existing.ID, principal.UserID)
	require.EqualValues(t, 2, userCount(t, env))
	require.Empty(t, externalRowOf(t, env, existing.ID).subject)
	created := externalRowOf(t, env, principal.UserID)
	require.False(t, created.hasMail, "an unverified email is not stored")
	require.Equal(t, "sub-9", created.subject)
}

func TestAnEmailOfAnAccountLinkedElsewhereIsNotTakenOver(t *testing.T) {
	env := externalEnv(t, externalAuth())
	_, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)

	_, err = signInExternal(t, env, externalPerson("sub-2", "ada@example.test"))

	require.ErrorIs(t, err, store.ErrExternalAccessDenied)
	require.EqualValues(t, 1, userCount(t, env))
}

func TestAChangedEmailIsSyncedWhileItIsFree(t *testing.T) {
	env := externalEnv(t, externalAuth())
	first, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)
	env.AddUserWithEmail(t, "grace", store.RoleMember, "grace@example.test")

	_, err = signInExternal(t, env, externalPerson("sub-1", "ada@new.example.test"))
	require.NoError(t, err)
	require.Equal(t, "ada@new.example.test", externalRowOf(t, env, first.UserID).email)

	_, err = signInExternal(t, env, externalPerson("sub-1", "grace@example.test"))
	require.NoError(t, err)
	require.Equal(t, "ada@new.example.test", externalRowOf(t, env, first.UserID).email, "an email held by another account is not taken")
}

func TestTheAdminGroupDecidesTheRoleOnEverySignIn(t *testing.T) {
	env := externalEnv(t, externalAuth())
	admin := externalPerson("sub-1", "ada@example.test")
	admin.Groups = []string{"staff", "nabu-admins"}
	admin.GroupsStated = true

	granted, err := signInExternal(t, env, admin)
	require.NoError(t, err)
	require.Equal(t, store.RoleAdmin, externalRowOf(t, env, granted.UserID).role)

	admin.Groups = []string{"staff"}
	_, err = signInExternal(t, env, admin)
	require.NoError(t, err)
	require.Equal(t, store.RoleMember, externalRowOf(t, env, granted.UserID).role)
}

func TestWithoutAnAdminGroupTheFirstPersonIsTheAdministrator(t *testing.T) {
	auth := externalAuth()
	auth.AdminGroup = ""
	env := externalEnv(t, auth)

	first, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)
	second, err := signInExternal(t, env, externalPerson("sub-2", "grace@example.test"))
	require.NoError(t, err)

	require.Equal(t, store.RoleAdmin, externalRowOf(t, env, first.UserID).role)
	require.Equal(t, store.RoleMember, externalRowOf(t, env, second.UserID).role)
}

func TestAMissingRequiredGroupIsRefused(t *testing.T) {
	auth := externalAuth()
	auth.RequiredGroup = "nabu-users"
	env := externalEnv(t, auth)
	outsider := externalPerson("sub-1", "ada@example.test")
	outsider.Groups = []string{"staff"}

	_, err := signInExternal(t, env, outsider)
	require.ErrorIs(t, err, store.ErrExternalAccessDenied)
	require.Zero(t, userCount(t, env))

	outsider.Groups = []string{"nabu-users"}
	_, err = signInExternal(t, env, outsider)
	require.NoError(t, err)
}

func TestServiceIdentitiesAndIdentitiesWithoutEmailAreRefused(t *testing.T) {
	env := externalEnv(t, externalAuth())
	machine := externalPerson("sub-1", "robot@example.test")
	machine.Machine = true
	nameless := externalPerson("sub-2", "")

	for name, identity := range map[string]store.ExternalIdentity{"service": machine, "no email": nameless} {
		t.Run(name, func(t *testing.T) {
			_, err := signInExternal(t, env, identity)
			require.ErrorIs(t, err, store.ErrExternalAccessDenied)
		})
	}
	require.Zero(t, userCount(t, env))
}

func TestScopesMapToTheCredentialScope(t *testing.T) {
	env := externalEnv(t, externalAuth())
	cases := map[string]struct {
		scopes   []string
		unscoped bool
		surface  store.ExternalSurface
		want     store.Scope
		refused  bool
	}{
		"write implies read and write": {scopes: []string{"nabu:write", "nabu:read"}, surface: store.SurfaceMCP, want: store.ScopeReadWrite},
		"write alone":                  {scopes: []string{"nabu:write"}, surface: store.SurfaceMCP, want: store.ScopeReadWrite},
		"read alone":                   {scopes: []string{"nabu:read"}, surface: store.SurfaceAPI, want: store.ScopeRead},
		"absent scope claim for api":   {surface: store.SurfaceAPI, refused: true},
		"absent scope claim for mcp":   {surface: store.SurfaceMCP, refused: true},
		"unrelated scopes for the api": {scopes: []string{"openid"}, surface: store.SurfaceAPI, refused: true},
		"no scope claim for the api":   {unscoped: true, surface: store.SurfaceAPI, want: store.ScopeReadWrite},
		"no scope claim for mcp":       {unscoped: true, surface: store.SurfaceMCP, refused: true},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			identity := externalPerson("sub-1", "ada@example.test")
			identity.Scopes, identity.BrowserSession = c.scopes, c.unscoped

			principal, err := store.SignInExternal(context.Background(), env.System, env.Deps, identity, c.surface)

			if c.refused {
				require.ErrorIs(t, err, store.ErrExternalAccessDenied)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.want, principal.Scope)
		})
	}
}

func TestAnExternalPrincipalResolvesToItsRecordedRole(t *testing.T) {
	env := externalEnv(t, externalAuth())
	identity := externalPerson("sub-1", "ada@example.test")
	identity.Groups = []string{"nabu-admins"}
	principal, err := signInExternal(t, env, identity)
	require.NoError(t, err)

	actor, err := store.ResolveActor(context.Background(), env.System, principal)

	require.NoError(t, err)
	require.Equal(t, store.Actor{UserID: principal.UserID, Role: store.RoleAdmin, Scope: store.ScopeReadWrite, Authenticated: true, Credential: store.CredentialExternal}, actor)
}

func TestPasswordAndInviteOperationsAreOffOutsideBuiltinMode(t *testing.T) {
	env := externalEnv(t, externalAuth())
	admin := env.AddUser(t, "admin", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeReadWrite)

	_, signUp := store.SignUp(context.Background(), env.System, store.SignUpArgs{Email: "a@example.test", Username: "someone", Password: storetest.Password})
	_, login := store.Login(context.Background(), env.System, store.LoginArgs{Username: "admin", Password: storetest.Password})
	_, invite := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: "b@example.test"})
	_, key := store.Mutate(context.Background(), caller, store.CreateApiKey, store.CreateApiKeyArgs{Name: "cli"})
	_, password := store.Mutate(context.Background(), caller, store.ChangePassword, store.ChangePasswordArgs{CurrentPassword: storetest.Password, NewPassword: "another correct horse"})

	for name, err := range map[string]error{"signUp": signUp, "login": login, "createInvite": invite, "createApiKey": key, "changePassword": password} {
		require.Error(t, err, name)
		require.True(t, errors.Is(err, golem.CodeForbidden), "%s: %v", name, err)
	}
}

func TestSetupStatusReportsTheAuthMode(t *testing.T) {
	auth := externalAuth()
	auth.SignOutURL = "https://idp.test/sign-out"
	env := externalEnv(t, auth)

	status, err := store.Query(context.Background(), env.Anonymous(t), store.SetupStatus, store.SetupStatusArgs{})

	require.NoError(t, err)
	require.Equal(t, "proxy", status.AuthMode)
	require.NotNil(t, status.SignOutURL)
	require.Equal(t, "https://idp.test/sign-out", *status.SignOutURL)
	require.False(t, status.NeedsAdmin)
}

func knownExternal(t *testing.T, env *storetest.Env, identity store.ExternalIdentity) (store.Principal, error) {
	t.Helper()
	identity.Scopes, identity.BrowserSession = []string{"nabu:write"}, false
	identity.GroupsStated = identity.Groups != nil
	return store.SignInKnownExternal(context.Background(), env.System, env.Deps, identity, store.SurfaceMCP)
}

func TestAKnownExternalIdentityWithoutGroupsIsRefusedWhenAGroupIsRequired(t *testing.T) {
	auth := externalAuth()
	auth.RequiredGroup = "nabu-users"
	env := externalEnv(t, auth)
	member := externalPerson("sub-1", "ada@example.test")
	member.Groups = []string{"nabu-users"}
	_, err := signInExternal(t, env, member)
	require.NoError(t, err)

	member.Groups = nil
	_, absent := knownExternal(t, env, member)
	member.Groups = []string{"other"}
	_, outside := knownExternal(t, env, member)

	require.ErrorIs(t, absent, store.ErrExternalAccessDenied)
	require.ErrorIs(t, outside, store.ErrExternalAccessDenied)
}

func TestAKnownExternalIdentityHasItsAdminRoleSynced(t *testing.T) {
	env := externalEnv(t, externalAuth())
	person := externalPerson("sub-1", "ada@example.test")
	person.Groups = []string{"nabu-admins"}
	first, err := signInExternal(t, env, person)
	require.NoError(t, err)
	require.Equal(t, store.RoleAdmin, externalRowOf(t, env, first.UserID).role)

	person.Groups = []string{"staff"}
	_, err = knownExternal(t, env, person)
	require.NoError(t, err)
	require.Equal(t, store.RoleMember, externalRowOf(t, env, first.UserID).role)

	person.Groups = []string{"nabu-admins"}
	_, err = knownExternal(t, env, person)
	require.NoError(t, err)
	require.Equal(t, store.RoleAdmin, externalRowOf(t, env, first.UserID).role)
}

func oidcAuth() config.Auth {
	return config.Auth{Mode: config.AuthOIDC, ReadScope: "nabu:read", WriteScope: "nabu:write", ExternalIssuer: externalIssuer, SessionMaxAge: 12 * time.Hour}
}

func authenticateSession(t *testing.T, env *storetest.Env, token store.AccessToken) (store.Principal, store.Credential, error) {
	t.Helper()
	return store.AuthenticateBearer(context.Background(), env.System, env.Deps, token.Token)
}

func signedInExternally(t *testing.T, env *storetest.Env) (store.Principal, store.AccessToken) {
	t.Helper()
	principal, err := signInExternal(t, env, externalPerson("sub-1", "ada@example.test"))
	require.NoError(t, err)
	token, err := store.StartExternalBrowserSession(context.Background(), env.System, env.Deps, principal.UserID)
	require.NoError(t, err)
	return principal, token
}

func TestInOidcModeOnlySessionsFromTheSignInAreAccepted(t *testing.T) {
	env := externalEnv(t, oidcAuth())
	principal, issued := signedInExternally(t, env)
	builtin, err := env.Deps.Tokens.Issue(principal.UserID.String(), 0)
	require.NoError(t, err)

	_, _, accepted := authenticateSession(t, env, issued)
	_, _, refused := authenticateSession(t, env, store.AccessToken{Token: builtin.Value})

	require.NoError(t, accepted)
	require.ErrorIs(t, refused, store.ErrCredentialRejected)
}

func TestInOidcModeASessionOfAnUnlinkedUserIsRefused(t *testing.T) {
	env := externalEnv(t, oidcAuth())
	local := env.AddUser(t, "local", store.RoleMember)
	token, err := store.StartExternalBrowserSession(context.Background(), env.System, env.Deps, local.ID)
	require.NoError(t, err)

	_, _, err = authenticateSession(t, env, token)

	require.ErrorIs(t, err, store.ErrCredentialRejected)
}

func TestAnExternalSessionCannotBeRenewedPastTheMaximumAge(t *testing.T) {
	env := externalEnv(t, oidcAuth())
	principal, issued := signedInExternally(t, env)
	maxAge := env.Deps.Auth.SessionMaxAge
	start := env.Clock.Now()
	renewals := 0
	for env.Clock.Now().Before(start.Add(maxAge + 2*time.Hour)) {
		env.Clock.Advance(40 * time.Minute)
		sessionPrincipal, credential, err := authenticateSession(t, env, issued)
		if err != nil {
			require.ErrorIs(t, err, store.ErrCredentialRejected)
			require.GreaterOrEqual(t, env.Clock.Now().Sub(start), maxAge)
			require.Positive(t, renewals)
			return
		}
		renewed, due, err := store.RenewBrowserSession(env.Deps, sessionPrincipal, credential)
		require.NoError(t, err)
		if due {
			renewals++
			require.False(t, renewed.ExpiresAt.After(start.Add(maxAge)), "renewed to %s", renewed.ExpiresAt)
			issued = renewed
		}
	}
	require.Fail(t, "the session outlived its maximum age", "user %s", principal.UserID)
}

func TestASignInWithoutAGroupsClaimKeepsTheAdminRole(t *testing.T) {
	env := externalEnv(t, externalAuth())
	admin := externalPerson("sub-1", "ada@example.test")
	admin.Groups = []string{"nabu-admins"}
	admin.GroupsStated = true
	granted, err := signInExternal(t, env, admin)
	require.NoError(t, err)

	admin.Groups = nil
	admin.GroupsStated = false
	_, err = signInExternal(t, env, admin)

	require.NoError(t, err)
	require.Equal(t, store.RoleAdmin, externalRowOf(t, env, granted.UserID).role)
}

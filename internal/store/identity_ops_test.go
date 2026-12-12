package store_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	identityPassword     = "correct horse battery"
	identityInviteeEmail = "invitee@example.test"
)

func identityEmail(username string) string {
	return strings.ToLower(username) + "@example.test"
}

func identitySignUp(env *storetest.Env, t *testing.T, username, inviteCode string) (store.AccessToken, error) {
	t.Helper()
	args := store.SignUpArgs{Email: identityEmail(username), Username: username, Password: identityPassword}
	if inviteCode != "" {
		args.Email = identityInviteeEmail
		args.InviteCode = golem.InputValueOf(inviteCode)
	}
	return store.Mutate(context.Background(), env.Anonymous(t), store.SignUp, args)
}

func identityRoleOf(t *testing.T, env *storetest.Env, username string) store.Role {
	t.Helper()
	user, err := env.System.Users.FindUnique(context.Background(), store.Users.ByUsername.Value(username), store.Users.Select(store.Users.Role))
	if err != nil {
		t.Fatalf("read user %s: %v", username, err)
	}
	role, _ := golem.Value(user, store.Users.Role).Get()
	return role
}

func identityUserCount(t *testing.T, env *storetest.Env) int64 {
	t.Helper()
	count, err := env.System.Users.Count(context.Background())
	if err != nil {
		t.Fatalf("count users: %v", err)
	}
	return count
}

func identityInvite(t *testing.T, env *storetest.Env, admin storetest.TestUser, days ...int32) (string, golem.UUID) {
	t.Helper()
	args := store.CreateInviteArgs{Email: identityInviteeEmail}
	if len(days) > 0 {
		args.ExpiresInDays = golem.InputValueOf(days[0])
	}
	created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, args)
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	id, ok := golem.Value(created.Invite, store.Invites.ID).Get()
	if !ok {
		t.Fatal("created invite does not carry its id")
	}
	return created.Code, id
}

func identityRefusedWith(t *testing.T, err error, reason golem.Reason) {
	t.Helper()
	if !errors.Is(err, reason) {
		t.Fatalf("error = %v, want reason %s", err, reason)
	}
}

func identityInviteUsedBy(t *testing.T, env *storetest.Env, id golem.UUID) (golem.UUID, bool) {
	t.Helper()
	invite, err := env.System.Invites.FindUnique(context.Background(), store.Invites.ByID.Value(id), store.Invites.Select(store.Invites.UsedBy))
	if err != nil {
		t.Fatalf("read invite: %v", err)
	}
	return golem.Value(invite, store.Invites.UsedBy).Get()
}

func TestFirstSignUpBecomesAdminWithoutInvite(t *testing.T) {
	env := storetest.New(t)

	token, err := identitySignUp(env, t, "Owner", "")
	if err != nil {
		t.Fatalf("first signup: %v", err)
	}
	if token.Token == "" || !token.ExpiresAt.After(env.Clock.Now()) {
		t.Fatalf("signup did not log the user in: %+v", token)
	}
	if role := identityRoleOf(t, env, "owner"); role != store.RoleAdmin {
		t.Fatalf("first user role = %s, want admin", role)
	}
}

func TestSignUpAfterFirstUserRequiresInvite(t *testing.T) {
	env := storetest.New(t)
	env.AddUser(t, "owner", store.RoleAdmin)

	_, err := identitySignUp(env, t, "stranger", "")
	identityRefusedWith(t, err, "INVITE_REQUIRED")
	_, err = identitySignUp(env, t, "stranger", "inv_notarealcode")
	identityRefusedWith(t, err, "INVITE_INVALID")
	if count := identityUserCount(t, env); count != 1 {
		t.Fatalf("users = %d, want 1", count)
	}
}

func TestSignUpWithInviteCreatesMemberAndMarksInviteUsed(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	if _, err := identitySignUp(env, t, "guest", code); err != nil {
		t.Fatalf("signup with invite: %v", err)
	}
	if role := identityRoleOf(t, env, "guest"); role != store.RoleMember {
		t.Fatalf("invited user role = %s, want member", role)
	}
	guest, err := env.System.Users.FindUnique(context.Background(), store.Users.ByUsername.Value("guest"), store.Users.Select(store.Users.ID))
	if err != nil {
		t.Fatal(err)
	}
	guestID, _ := golem.Value(guest, store.Users.ID).Get()
	if usedBy, ok := identityInviteUsedBy(t, env, inviteID); !ok || usedBy != guestID {
		t.Fatalf("invite used_by = %v (set %v), want %v", usedBy, ok, guestID)
	}
}

func TestInviteCodeIsSingleUse(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, _ := identityInvite(t, env, admin)

	if _, err := identitySignUp(env, t, "first", code); err != nil {
		t.Fatalf("first use: %v", err)
	}
	_, err := identitySignUp(env, t, "second", code)
	identityRefusedWith(t, err, "INVITE_USED")
	if count := identityUserCount(t, env); count != 2 {
		t.Fatalf("users = %d, want owner and first only", count)
	}
}

func TestConcurrentSignUpsWithOneInviteCreateOneUser(t *testing.T) {
	const contenders = 8
	for round := range 5 {
		t.Run(fmt.Sprintf("round %d", round), func(t *testing.T) {
			env := storetest.New(t)
			admin := env.AddUser(t, "owner", store.RoleAdmin)
			code, _ := identityInvite(t, env, admin)

			results := make([]error, contenders)
			var group sync.WaitGroup
			for index := range contenders {
				group.Go(func() {
					_, results[index] = identitySignUp(env, t, fmt.Sprintf("guest%d", index), code)
				})
			}
			group.Wait()

			succeeded := 0
			for _, err := range results {
				switch {
				case err == nil:
					succeeded++
				case errors.Is(err, golem.Reason("INVITE_USED")):
				default:
					t.Fatalf("loser failed with %v, want INVITE_USED", err)
				}
			}
			if succeeded != 1 {
				t.Fatalf("%d signups succeeded, want exactly 1", succeeded)
			}
			if count := identityUserCount(t, env); count != 2 {
				t.Fatalf("users = %d, want owner plus one guest", count)
			}
		})
	}
}

func TestConcurrentFirstSignUpsCreateExactlyOneAdmin(t *testing.T) {
	const contenders = 10
	for round := range 20 {
		t.Run(fmt.Sprintf("round %d", round), func(t *testing.T) {
			env := storetest.New(t)

			results := make([]error, contenders)
			var group sync.WaitGroup
			for index := range contenders {
				group.Go(func() {
					_, results[index] = identitySignUp(env, t, fmt.Sprintf("claimant%d", index), "")
				})
			}
			group.Wait()

			succeeded := 0
			for _, err := range results {
				switch {
				case err == nil:
					succeeded++
				case errors.Is(err, golem.Reason("INVITE_REQUIRED")):
				default:
					t.Fatalf("loser failed with %v, want INVITE_REQUIRED", err)
				}
			}
			admins, err := env.System.Users.Count(context.Background(), store.Users.Where(store.Users.Role.Eq(store.RoleAdmin)))
			if err != nil {
				t.Fatal(err)
			}
			if users := identityUserCount(t, env); succeeded != 1 || admins != 1 || users != 1 {
				t.Fatalf("%d signups succeeded, %d admins, %d users; want exactly one of each", succeeded, admins, users)
			}
		})
	}
}

func TestExpiredInviteIsRefused(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, _ := identityInvite(t, env, admin, 2)

	env.Clock.Advance(2*24*time.Hour + time.Minute)

	_, err := identitySignUp(env, t, "late", code)
	identityRefusedWith(t, err, "INVITE_EXPIRED")
	if count := identityUserCount(t, env); count != 1 {
		t.Fatalf("users = %d, want 1", count)
	}
}

func TestRevokedInviteIsRefused(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	revoked, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.RevokeInvite, store.RevokeInviteArgs{ID: inviteID})
	if err != nil {
		t.Fatalf("revoke invite: %v", err)
	}
	if !golem.Value(revoked, store.Invites.RevokedAt).IsPresent() {
		t.Fatal("revoked invite does not report revoked_at")
	}

	_, err = identitySignUp(env, t, "guest", code)
	identityRefusedWith(t, err, "INVITE_INVALID")
}

func TestRevokingAUsedInviteIsRefused(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)
	if _, err := identitySignUp(env, t, "guest", code); err != nil {
		t.Fatal(err)
	}

	_, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.RevokeInvite, store.RevokeInviteArgs{ID: inviteID})
	identityRefusedWith(t, err, "INVITE_USED")
}

func TestFailedSignUpDoesNotBurnTheInvite(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	_, err := identitySignUp(env, t, "Owner", code)
	identityRefusedWith(t, err, "USERNAME_TAKEN")
	if _, used := identityInviteUsedBy(t, env, inviteID); used {
		t.Fatal("a refused signup consumed the invite")
	}
	if _, err = identitySignUp(env, t, "guest", code); err != nil {
		t.Fatalf("invite is unusable after a refused signup: %v", err)
	}
}

func TestSignUpRefusesInvalidUsernameAndWeakPassword(t *testing.T) {
	env := storetest.New(t)
	anonymous := env.Anonymous(t)

	_, err := store.Mutate(context.Background(), anonymous, store.SignUp, store.SignUpArgs{Email: "owner@example.test", Username: "no spaces!", Password: identityPassword})
	identityRefusedWith(t, err, "INVALID_USERNAME")
	_, err = store.Mutate(context.Background(), anonymous, store.SignUp, store.SignUpArgs{Email: "owner@example.test", Username: "owner", Password: "short"})
	identityRefusedWith(t, err, "WEAK_PASSWORD")
	if count := identityUserCount(t, env); count != 0 {
		t.Fatalf("users = %d, want 0", count)
	}
}

func TestMemberCannotCreateInvite(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)

	_, err := store.Mutate(context.Background(), env.Caller(t, member, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})
	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("error = %v, want FORBIDDEN", err)
	}
}

func TestInviteExpiryIsBoundedByTheCap(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeReadWrite)

	for _, days := range []int32{0, -1, 31} {
		_, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail, ExpiresInDays: golem.InputValueOf(days)})
		identityRefusedWith(t, err, "INVALID_EXPIRY")
	}
	created, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail, ExpiresInDays: golem.InputValueOf(int32(30))})
	if err != nil {
		t.Fatalf("30 days: %v", err)
	}
	expiresAt, _ := golem.Value(created.Invite, store.Invites.ExpiresAt).Get()
	if want := env.Clock.Now().Add(30 * 24 * time.Hour); !expiresAt.Equal(want) {
		t.Fatalf("expires_at = %v, want %v", expiresAt, want)
	}
	defaulted, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt, _ = golem.Value(defaulted.Invite, store.Invites.ExpiresAt).Get()
	if want := env.Clock.Now().Add(7 * 24 * time.Hour); !expiresAt.Equal(want) {
		t.Fatalf("default expires_at = %v, want %v", expiresAt, want)
	}
}

func TestAdminReadsOnlyOwnInvitesAndNeverTheCodeHash(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	first := env.AddUser(t, "first", store.RoleAdmin)
	second := env.AddUser(t, "second", store.RoleAdmin)
	identityInvite(t, env, first)
	identityInvite(t, env, second)
	caller := env.Caller(t, first, store.ScopeRead)

	invites, err := caller.Invites.FindMany(ctx, store.Invites.Where(golem.All[store.Invite]()), store.Invites.Select(store.Invites.Email))
	if err != nil || len(invites) != 1 {
		t.Fatalf("invites = %d, error %v; want only the admin's own", len(invites), err)
	}
	if _, err = caller.Invites.FindMany(ctx, store.Invites.Where(golem.All[store.Invite]()), store.Invites.Select(store.Invites.CodeHash)); err == nil {
		t.Fatal("the code hash is readable")
	}
}

func TestLoginSucceedsAndRefusesBadCredentialsWithOneCode(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	anonymous := env.Anonymous(t)

	token, err := store.Mutate(ctx, anonymous, store.Login, store.LoginArgs{Username: "Alice", Password: storetest.Password})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	principal, bearer, err := store.AuthenticateBearer(ctx, env.System, env.Deps, token.Token)
	if err != nil || principal.UserID != alice.ID || bearer.Kind != store.CredentialJWT {
		t.Fatalf("login token resolves to %+v %+v, error %v", principal, bearer, err)
	}

	for name, args := range map[string]store.LoginArgs{
		"wrong password":  {Username: "alice", Password: "not the password"},
		"unknown user":    {Username: "nobody", Password: storetest.Password},
		"invalid name":    {Username: "bad name!", Password: storetest.Password},
		"oversize secret": {Username: "alice", Password: string(make([]byte, 200))},
	} {
		_, err := store.Mutate(ctx, anonymous, store.Login, args)
		if !errors.Is(err, golem.Reason("INVALID_CREDENTIALS")) {
			t.Fatalf("%s: error = %v, want INVALID_CREDENTIALS", name, err)
		}
	}
}

func TestLoginUnknownUserCostsAsMuchAsKnownUser(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	env.AddUser(t, "alice", store.RoleMember)
	anonymous := env.Anonymous(t)

	timeLogin := func(username string) time.Duration {
		started := time.Now()
		_, _ = store.AuthenticatePassword(ctx, anonymous, username, storetest.Password+"x")
		return time.Since(started)
	}
	median := func(username string) time.Duration {
		samples := make([]time.Duration, 5)
		for index := range samples {
			samples[index] = timeLogin(username)
		}
		sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
		return samples[len(samples)/2]
	}

	known, unknown := median("alice"), median("nobody")
	if unknown*2 < known {
		t.Fatalf("unknown user takes %v, known user %v: login timing reveals which usernames exist", unknown, known)
	}
}

func identityCreateKey(t *testing.T, env *storetest.Env, owner storetest.TestUser, args store.CreateApiKeyArgs) store.CreatedApiKey {
	t.Helper()
	created, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.CreateApiKey, args)
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	return created
}

func TestCreatedApiKeyIsShownOnceAndStoredOnlyAsHash(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	created := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "laptop"})

	if !credential.IsAPIKey(created.Key) {
		t.Fatalf("returned key %q lacks the api key marker", created.Key)
	}
	stored, err := env.System.ApiKeys.FindMany(ctx, store.ApiKeys.Where(golem.All[store.ApiKey]()), store.ApiKeys.Select(store.ApiKeys.KeyHash, store.ApiKeys.Scope, store.ApiKeys.ExpiresAt))
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored keys = %d, error %v", len(stored), err)
	}
	hash, _ := golem.Value(stored[0], store.ApiKeys.KeyHash).Get()
	if hash == created.Key || hash != credential.HashAPIKey(created.Key) {
		t.Fatalf("stored key hash %q is not the hash of the returned key", hash)
	}
	if scope, _ := golem.Value(stored[0], store.ApiKeys.Scope).Get(); scope != store.ScopeRead {
		t.Fatalf("default scope = %s, want read", scope)
	}
	if expiresAt, _ := golem.Value(stored[0], store.ApiKeys.ExpiresAt).Get(); !expiresAt.Equal(env.Clock.Now().Add(90 * 24 * time.Hour)) {
		t.Fatalf("default expiry = %v, want 90 days", expiresAt)
	}
}

func TestApiKeyExpiryIsBoundedByTheCap(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	for _, days := range []int32{0, 366} {
		_, err := store.Mutate(context.Background(), caller, store.CreateApiKey, store.CreateApiKeyArgs{Name: "k", ExpiresInDays: golem.InputValueOf(days)})
		identityRefusedWith(t, err, "INVALID_EXPIRY")
	}
	identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "max", ExpiresInDays: golem.InputValueOf(int32(365))})
}

func TestApiKeyResolvesToItsOwnerScopeAndExpiry(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	created := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "agent", Scope: golem.InputValueOf(store.ScopeReadWrite), ExpiresInDays: golem.InputValueOf(int32(10))})

	principal, bearer, err := store.AuthenticateBearer(ctx, env.System, env.Deps, created.Key)
	if err != nil {
		t.Fatalf("authenticate key: %v", err)
	}
	keyID, _ := golem.Value(created.ApiKey, store.ApiKeys.ID).Get()
	wantPrincipal := store.Principal{UserID: alice.ID, Scope: store.ScopeReadWrite, Authenticated: true, Credential: store.CredentialAPIKey, CredentialID: keyID}
	wantExpiry := env.Clock.Now().Add(10 * 24 * time.Hour)
	if principal != wantPrincipal || bearer.Kind != store.CredentialAPIKey || !bearer.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("resolved %+v %+v, want %+v expiring %v", principal, bearer, wantPrincipal, wantExpiry)
	}
}

func TestJwtResolvesToItsUserWithFullScope(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	token, err := identitySignUp(env, t, "owner", "")
	if err != nil {
		t.Fatal(err)
	}

	principal, bearer, err := store.AuthenticateBearer(ctx, env.System, env.Deps, token.Token)
	if err != nil {
		t.Fatalf("authenticate jwt: %v", err)
	}
	owner, err := env.System.Users.FindUnique(ctx, store.Users.ByUsername.Value("owner"), store.Users.Select(store.Users.ID))
	if err != nil {
		t.Fatal(err)
	}
	ownerID, _ := golem.Value(owner, store.Users.ID).Get()
	if principal != (store.Principal{UserID: ownerID, Scope: store.ScopeReadWrite, Authenticated: true, Credential: store.CredentialJWT}) {
		t.Fatalf("principal = %+v", principal)
	}
	if bearer.Kind != store.CredentialJWT || !bearer.ExpiresAt.Equal(token.ExpiresAt) {
		t.Fatalf("credential = %+v, want jwt expiring %v", bearer, token.ExpiresAt)
	}
}

func TestExpiredAPIKeyIsRejected(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	created := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "short", ExpiresInDays: golem.InputValueOf(int32(1))})

	env.Clock.Advance(24*time.Hour + time.Second)

	if _, _, err := store.AuthenticateBearer(context.Background(), env.System, env.Deps, created.Key); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("error = %v, want ErrCredentialRejected", err)
	}
}

func TestRevokedApiKeyIsRejectedAndRevokingTwiceIsHarmless(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	created := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "agent"})
	keyID, _ := golem.Value(created.ApiKey, store.ApiKeys.ID).Get()
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	first, err := store.Mutate(ctx, caller, store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID})
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	env.Clock.Advance(time.Hour)
	second, err := store.Mutate(ctx, caller, store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID})
	if err != nil {
		t.Fatalf("second revoke: %v", err)
	}

	firstAt, _ := golem.Value(first, store.ApiKeys.RevokedAt).Get()
	secondAt, _ := golem.Value(second, store.ApiKeys.RevokedAt).Get()
	if firstAt.IsZero() || !firstAt.Equal(secondAt) {
		t.Fatalf("revoked_at changed from %v to %v on a repeated revoke", firstAt, secondAt)
	}
	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, created.Key); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("error = %v, want ErrCredentialRejected", err)
	}
}

func TestUnknownCredentialsAreRejectedAsInvalidBearers(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	unknownKey, err := credential.NewAPIKey()
	if err != nil {
		t.Fatal(err)
	}

	for name, raw := range map[string]string{
		"unknown api key": unknownKey.Raw,
		"garbage":         "not-a-credential",
		"empty":           "",
	} {
		if _, _, err := store.AuthenticateBearer(ctx, env.System, env.Deps, raw); !errors.Is(err, store.ErrCredentialRejected) {
			t.Fatalf("%s: error = %v, want ErrCredentialRejected", name, err)
		}
	}
}

func TestExpiredJwtIsRejected(t *testing.T) {
	env := storetest.New(t)
	token, err := identitySignUp(env, t, "owner", "")
	if err != nil {
		t.Fatal(err)
	}

	env.Clock.Advance(2 * time.Hour)

	if _, _, err = store.AuthenticateBearer(context.Background(), env.System, env.Deps, token.Token); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("error = %v, want ErrCredentialRejected", err)
	}
}

func TestReadScopeApiKeyCannotWrite(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	readKey := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "reader"})
	readKeyID, _ := golem.Value(readKey.ApiKey, store.ApiKeys.ID).Get()

	principal, _, err := store.AuthenticateBearer(ctx, env.System, env.Deps, readKey.Key)
	if err != nil {
		t.Fatal(err)
	}
	caller, err := env.App.ForPrincipal(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = store.Mutate(ctx, caller, store.CreateApiKey, store.CreateApiKeyArgs{Name: "escalate"}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("createApiKey with a read key: error = %v, want FORBIDDEN", err)
	}
	if _, err = store.Mutate(ctx, caller, store.RevokeApiKey, store.RevokeApiKeyArgs{ID: readKeyID}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("revokeApiKey with a read key: error = %v, want FORBIDDEN", err)
	}
	keys, err := caller.ApiKeys.FindMany(ctx, store.ApiKeys.Where(golem.All[store.ApiKey]()), store.ApiKeys.Select(store.ApiKeys.Name))
	if err != nil || len(keys) != 1 {
		t.Fatalf("a read key must still read its owner's keys: %d keys, error %v", len(keys), err)
	}
}

func TestReadScopeAdminCannotManageInvites(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	_, inviteID := identityInvite(t, env, admin)
	caller := env.Caller(t, admin, store.ScopeRead)

	if _, err := store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("createInvite with read scope: error = %v, want FORBIDDEN", err)
	}
	if _, err := store.Mutate(ctx, caller, store.RevokeInvite, store.RevokeInviteArgs{ID: inviteID}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("revokeInvite with read scope: error = %v, want FORBIDDEN", err)
	}
}

func TestUsersCannotSeeOrRevokeEachOthersApiKeys(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceKey := identityCreateKey(t, env, alice, store.CreateApiKeyArgs{Name: "alice-key"})
	aliceKeyID, _ := golem.Value(aliceKey.ApiKey, store.ApiKeys.ID).Get()
	bobCaller := env.Caller(t, bob, store.ScopeReadWrite)

	keys, err := bobCaller.ApiKeys.FindMany(ctx, store.ApiKeys.Where(golem.All[store.ApiKey]()), store.ApiKeys.Select(store.ApiKeys.Name))
	if err != nil || len(keys) != 0 {
		t.Fatalf("bob sees %d keys, error %v; want none", len(keys), err)
	}
	if _, err = store.Mutate(ctx, bobCaller, store.RevokeApiKey, store.RevokeApiKeyArgs{ID: aliceKeyID}); err == nil {
		t.Fatal("bob revoked alice's key")
	}
	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, aliceKey.Key); err != nil {
		t.Fatalf("alice's key stopped working: %v", err)
	}
}

func TestRevokeInviteChecksScopeBeforeLookingUpTheInvite(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	_, existingID := identityInvite(t, env, admin)
	caller := env.Caller(t, admin, store.ScopeRead)

	for name, id := range map[string]golem.UUID{"existing invite": existingID, "unknown invite": {1}} {
		t.Run(name, func(t *testing.T) {
			_, err := store.Mutate(context.Background(), caller, store.RevokeInvite, store.RevokeInviteArgs{ID: id})
			if !errors.Is(err, golem.CodeForbidden) {
				t.Fatalf("error = %v, want FORBIDDEN", err)
			}
		})
	}
}

func TestReadScopeRefusalComesBeforeArgumentChecks(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeRead)
	zeroDays := golem.InputValueOf(int32(0))

	_, createInviteErr := store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail, ExpiresInDays: zeroDays})
	_, createKeyErr := store.Mutate(ctx, caller, store.CreateApiKey, store.CreateApiKeyArgs{Name: "agent", ExpiresInDays: zeroDays})
	_, revokeKeyErr := store.Mutate(ctx, caller, store.RevokeApiKey, store.RevokeApiKeyArgs{ID: golem.UUID{1}})
	for name, err := range map[string]error{"createInvite": createInviteErr, "createApiKey": createKeyErr, "revokeApiKey": revokeKeyErr} {
		if !errors.Is(err, golem.CodeForbidden) {
			t.Fatalf("%s with read scope and invalid arguments: error = %v, want FORBIDDEN", name, err)
		}
	}
}

func bearerCaller(t *testing.T, env *storetest.Env, raw string) *store.Caller[store.Principal] {
	t.Helper()
	principal, _, err := store.AuthenticateBearer(context.Background(), env.System, env.Deps, raw)
	if err != nil {
		t.Fatalf("authenticate bearer: %v", err)
	}
	caller, err := env.App.ForPrincipal(context.Background(), principal)
	if err != nil {
		t.Fatalf("caller for bearer: %v", err)
	}
	return caller
}

func authenticatedCallers(t *testing.T, env *storetest.Env, owner storetest.TestUser) map[string]*store.Caller[store.Principal] {
	t.Helper()
	jwt, err := store.Mutate(context.Background(), env.Anonymous(t), store.Login, store.LoginArgs{Username: owner.Username, Password: storetest.Password})
	if err != nil {
		t.Fatalf("login for jwt: %v", err)
	}
	key := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "probe"})
	return map[string]*store.Caller[store.Principal]{
		"api key": bearerCaller(t, env, key.Key),
		"jwt":     bearerCaller(t, env, jwt.Token),
	}
}

func requireAnonymousOnlyRefusal(t *testing.T, err error, operation string) {
	t.Helper()
	refused := refusalOf(t, err)
	if refused.Reason != "ANONYMOUS_ONLY" || refused.Operation != operation {
		t.Fatalf("refusal %s/%s on %q, want ANONYMOUS_ONLY on %q", refused.Code, refused.Reason, refused.Operation, operation)
	}
}

func TestLoginRefusesAuthenticatedCallersWithoutCheckingThePassword(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	for name, caller := range authenticatedCallers(t, env, alice) {
		t.Run(name, func(t *testing.T) {
			_, err := store.Mutate(context.Background(), caller, store.Login, store.LoginArgs{Username: alice.Username, Password: storetest.Password})

			requireAnonymousOnlyRefusal(t, err, "login")
		})
	}
}

func TestSignUpRefusesAuthenticatedCallersAndCreatesNoUser(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	callers := authenticatedCallers(t, env, alice)
	usersBefore := identityUserCount(t, env)
	for name, caller := range callers {
		t.Run(name, func(t *testing.T) {
			_, err := store.Mutate(context.Background(), caller, store.SignUp, store.SignUpArgs{Email: "mallory@example.test", Username: "mallory", Password: identityPassword})

			requireAnonymousOnlyRefusal(t, err, "signUp")
			if users := identityUserCount(t, env); users != usersBefore {
				t.Fatalf("%d users after refused sign up, want %d", users, usersBefore)
			}
		})
	}
}

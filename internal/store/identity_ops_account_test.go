package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func identityEmailOf(t *testing.T, env *storetest.Env, username string) string {
	t.Helper()
	user, err := env.System.Users.FindUnique(context.Background(), store.Users.ByUsername.Value(username), store.Users.Select(store.Users.Email))
	if err != nil {
		t.Fatalf("read user %s: %v", username, err)
	}
	email, _ := golem.Value(user, store.Users.Email).Get()
	return email
}

func identitySignUpWithEmail(env *storetest.Env, t *testing.T, username, email, inviteCode string) error {
	t.Helper()
	args := store.SignUpArgs{Email: email, Username: username, Password: identityPassword}
	if inviteCode != "" {
		args.InviteCode = golem.InputValueOf(inviteCode)
	}
	_, err := store.SignUp(context.Background(), env.System, args)
	return err
}

func TestSignUpRequiresAValidEmailAndCreatesNoUserWithout(t *testing.T) {
	env := storetest.New(t)

	for name, email := range map[string]string{
		"missing":      "",
		"no at sign":   "owner.example.test",
		"display name": "Owner <owner@example.test>",
		"two at signs": "a@b@example.test",
	} {
		t.Run(name, func(t *testing.T) {
			identityRefusedWith(t, identitySignUpWithEmail(env, t, "owner", email, ""), "INVALID_EMAIL")
		})
	}
	if count := identityUserCount(t, env); count != 0 {
		t.Fatalf("users = %d, want 0", count)
	}
}

func TestSignUpStoresTheEmailTrimmedAndLowercased(t *testing.T) {
	env := storetest.New(t)

	if err := identitySignUpWithEmail(env, t, "owner", "  Owner@Example.TEST ", ""); err != nil {
		t.Fatalf("signup: %v", err)
	}

	if got := identityEmailOf(t, env, "owner"); got != "owner@example.test" {
		t.Fatalf("stored email = %q", got)
	}
}

func TestSignUpWithInviteMustUseTheInvitedAddress(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	err := identitySignUpWithEmail(env, t, "guest", "someone.else@example.test", code)

	identityRefusedWith(t, err, "INVITE_INVALID")
	if _, used := identityInviteUsedBy(t, env, inviteID); used {
		t.Fatal("a mismatched signup consumed the invite")
	}
	if count := identityUserCount(t, env); count != 1 {
		t.Fatalf("users = %d, want only the admin", count)
	}
}

func TestSignUpMatchesTheInvitedAddressIgnoringCase(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, _ := identityInvite(t, env, admin)

	if err := identitySignUpWithEmail(env, t, "guest", " INVITEE@Example.test", code); err != nil {
		t.Fatalf("signup: %v", err)
	}

	if got := identityEmailOf(t, env, "guest"); got != identityInviteeEmail {
		t.Fatalf("stored email = %q, want %q", got, identityInviteeEmail)
	}
}

func TestSignUpRefusesAnEmailAnotherUserHolds(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUserWithEmail(t, "owner", store.RoleAdmin, identityInviteeEmail)
	code, inviteID := identityInvite(t, env, admin)

	err := identitySignUpWithEmail(env, t, "guest", identityInviteeEmail, code)

	identityRefusedWith(t, err, "EMAIL_TAKEN")
	if _, used := identityInviteUsedBy(t, env, inviteID); used {
		t.Fatal("a refused signup consumed the invite")
	}
}

func TestCreateInviteRequiresAValidEmail(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeReadWrite)

	for _, email := range []string{"", "not-an-address"} {
		_, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: email})
		identityRefusedWith(t, err, "INVALID_EMAIL")
	}
	count, err := env.System.Invites.Count(context.Background())
	if err != nil || count != 0 {
		t.Fatalf("invites = %d, error %v; want none", count, err)
	}
}

func TestCreateInviteStoresTheNormalizedEmail(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)

	created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: " Guest@Example.TEST"})
	if err != nil {
		t.Fatal(err)
	}

	if email, _ := golem.Value(created.Invite, store.Invites.Email).Get(); email != "guest@example.test" {
		t.Fatalf("invite email = %q", email)
	}
}

func changePassword(t *testing.T, caller *store.Caller[store.Principal], current, next string) error {
	t.Helper()
	_, err := store.Mutate(context.Background(), caller, store.ChangePassword, store.ChangePasswordArgs{CurrentPassword: current, NewPassword: next})
	return err
}

func TestChangePasswordReplacesThePasswordAndRejectsEveryEarlierToken(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	before, err := identitySignUp(env, t, "owner", "")
	if err != nil {
		t.Fatal(err)
	}
	principal, _, err := store.AuthenticateBearer(ctx, env.System, env.Deps, before.Token)
	if err != nil {
		t.Fatalf("token before the change: %v", err)
	}
	owner := storetest.TestUser{ID: principal.UserID, Username: "owner"}

	if err = changePassword(t, env.Caller(t, owner, store.ScopeReadWrite), identityPassword, "an entirely new passphrase"); err != nil {
		t.Fatalf("change password: %v", err)
	}

	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, before.Token); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("earlier token error = %v, want ErrCredentialRejected", err)
	}
	if _, err = store.Login(ctx, env.System, store.LoginArgs{Username: "owner", Password: identityPassword}); err == nil {
		t.Fatal("the old password still logs in")
	}
	after, err := store.Login(ctx, env.System, store.LoginArgs{Username: "owner", Password: "an entirely new passphrase"})
	if err != nil {
		t.Fatalf("login with the new password: %v", err)
	}
	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, after.Token); err != nil {
		t.Fatalf("token issued after the change: %v", err)
	}
}

func TestChangePasswordRevokesApiKeysAndOAuthGrantsButNotOtherUsersTokens(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	owner := env.AddUser(t, "owner", store.RoleAdmin)
	key := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "stale"})
	client := oauthClient(t, env)
	grant := oauthIssued(t, env, client, owner, store.ScopeReadWrite)
	other := env.AddUser(t, "other", store.RoleMember)
	otherToken, err := env.Deps.Tokens.Issue(other.ID.String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	otherKey := identityCreateKey(t, env, other, store.CreateApiKeyArgs{Name: "other"})

	if err = changePassword(t, env.Caller(t, owner, store.ScopeReadWrite), storetest.Password, "an entirely new passphrase"); err != nil {
		t.Fatalf("change password: %v", err)
	}

	requireRejected(t, env, key.Key, "api key after the change")
	requireRejected(t, env, grant.AccessToken, "oauth access token after the change")
	if _, err = oauthRefresh(env, client, grant.RefreshToken, store.ScopeReadWrite); err == nil {
		t.Fatal("oauth refresh token survived the password change")
	}
	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, otherToken.Value); err != nil {
		t.Fatalf("another user's token after the change: %v", err)
	}
	if _, _, err = store.AuthenticateBearer(ctx, env.System, env.Deps, otherKey.Key); err != nil {
		t.Fatalf("another user's api key after the change: %v", err)
	}
}

func TestChangePasswordRefusals(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, owner, store.ScopeReadWrite)

	identityRefusedWith(t, changePassword(t, caller, "not the password", "an entirely new passphrase"), "WRONG_PASSWORD")
	identityRefusedWith(t, changePassword(t, caller, storetest.Password, "short"), "WEAK_PASSWORD")
	identityRefusedWith(t, changePassword(t, caller, storetest.Password, storetest.Password), "PASSWORD_UNCHANGED")
	if err := changePassword(t, env.Caller(t, owner, store.ScopeRead), storetest.Password, "an entirely new passphrase"); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("read scope error = %v, want FORBIDDEN", err)
	}
	if err := changePassword(t, env.Anonymous(t), storetest.Password, "an entirely new passphrase"); err == nil {
		t.Fatal("an anonymous caller changed a password")
	}
	if _, err := store.Login(context.Background(), env.System, store.LoginArgs{Username: "owner", Password: storetest.Password}); err != nil {
		t.Fatalf("a refused change altered the password: %v", err)
	}
}

func TestTokenForAnUnknownUserIsRejected(t *testing.T) {
	env := storetest.New(t)
	ghost, err := env.Deps.Tokens.Issue(golem.UUID{1}.String(), 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err = store.AuthenticateBearer(context.Background(), env.System, env.Deps, ghost.Value); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("error = %v, want ErrCredentialRejected", err)
	}
}

func TestViewerReturnsTheCallersOwnUserAndNilWhenAnonymous(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	owner := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")
	env.AddUser(t, "member", store.RoleMember)

	viewed, err := store.Query(ctx, env.Caller(t, owner, store.ScopeRead), store.Viewer, store.ViewerArgs{})
	if err != nil || viewed == nil {
		t.Fatalf("viewer = %v, error %v", viewed, err)
	}
	if username, _ := golem.Value(*viewed, store.Users.Username).Get(); username != "owner" {
		t.Fatalf("viewer username = %q", username)
	}
	if role, _ := golem.Value(*viewed, store.Users.Role).Get(); role != store.RoleAdmin {
		t.Fatalf("viewer role = %q", role)
	}
	if email, _ := golem.Value(*viewed, store.Users.Email).Get(); email != "owner@example.test" {
		t.Fatalf("viewer email = %q", email)
	}
	anonymous, err := store.Query(ctx, env.Anonymous(t), store.Viewer, store.ViewerArgs{})
	if err != nil || anonymous != nil {
		t.Fatalf("anonymous viewer = %v, error %v; want nil", anonymous, err)
	}
}

func TestSetMyEmailNormalizesAndStoresTheAddress(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")

	row, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.SetMyEmail, store.SetMyEmailArgs{Email: " Me@Example.TEST "})
	if err != nil {
		t.Fatalf("set email: %v", err)
	}

	if email, _ := golem.Value(row, store.Users.Email).Get(); email != "me@example.test" {
		t.Fatalf("returned email = %q", email)
	}
	if got := identityEmailOf(t, env, "owner"); got != "me@example.test" {
		t.Fatalf("stored email = %q", got)
	}
}

func TestSetMyEmailRefusals(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	owner := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "first@example.test")
	env.AddUserWithEmail(t, "member", store.RoleMember, "member@example.test")
	caller := env.Caller(t, owner, store.ScopeReadWrite)

	_, err := store.Mutate(ctx, caller, store.SetMyEmail, store.SetMyEmailArgs{Email: "nonsense"})
	identityRefusedWith(t, err, "INVALID_EMAIL")
	_, err = store.Mutate(ctx, caller, store.SetMyEmail, store.SetMyEmailArgs{Email: "MEMBER@example.test"})
	identityRefusedWith(t, err, "EMAIL_TAKEN")
	_, err = store.Mutate(ctx, env.Caller(t, owner, store.ScopeRead), store.SetMyEmail, store.SetMyEmailArgs{Email: "owner@example.test"})
	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("read scope error = %v, want FORBIDDEN", err)
	}
	if _, err = store.Mutate(ctx, caller, store.SetMyEmail, store.SetMyEmailArgs{Email: "owner@example.test"}); err != nil {
		t.Fatalf("set email: %v", err)
	}
	if _, err = store.Mutate(ctx, caller, store.SetMyEmail, store.SetMyEmailArgs{Email: "OWNER@example.test"}); err != nil {
		t.Fatalf("setting one's own address again: %v", err)
	}
	if got := identityEmailOf(t, env, "member"); got != "member@example.test" {
		t.Fatalf("another user's email changed to %q", got)
	}
}

func TestSetupStatusAnswersAnonymouslyWithTwoFlags(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)

	empty, err := store.Query(ctx, env.Anonymous(t), store.SetupStatus, store.SetupStatusArgs{})
	if err != nil || empty != (store.SetupStatusResult{NeedsAdmin: true, AuthMode: "builtin"}) {
		t.Fatalf("empty instance status = %+v, error %v", empty, err)
	}

	admin := env.AddUser(t, "owner", store.RoleAdmin)
	env.ConfigureMail(t, admin, smtpfake.New(t))
	configured, err := store.Query(ctx, env.Anonymous(t), store.SetupStatus, store.SetupStatusArgs{})
	if err != nil || configured != (store.SetupStatusResult{MailConfigured: true, AuthMode: "builtin"}) {
		t.Fatalf("configured instance status = %+v, error %v", configured, err)
	}
}

func TestSetMyEmailSetsTheAddressOfAUserWhoHasNone(t *testing.T) {
	env := storetest.New(t)
	imported := env.AddUser(t, "imported", store.RoleMember)

	_, err := store.Mutate(context.Background(), env.Caller(t, imported, store.ScopeReadWrite), store.SetMyEmail, store.SetMyEmailArgs{Email: "Imported@Example.test"})
	if err != nil {
		t.Fatalf("set email of a user without one: %v", err)
	}

	if got := identityEmailOf(t, env, "imported"); got != "imported@example.test" {
		t.Fatalf("stored email = %q", got)
	}
}

func TestCreateInviteSaysWhetherTheInviteIsBeingEmailed(t *testing.T) {
	t.Run("with a mail server", func(t *testing.T) {
		env := storetest.New(t)
		admin := mailAdmin(t, env)
		env.ConfigureMail(t, admin, smtpfake.New(t))

		created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})

		if err != nil || !created.Emailed {
			t.Fatalf("create invite emailed = %v, error %v; want emailed", created.Emailed, err)
		}
	})

	t.Run("without a mail server", func(t *testing.T) {
		env := storetest.New(t)
		admin := mailAdmin(t, env)

		created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})

		if err != nil || created.Emailed {
			t.Fatalf("create invite emailed = %v, error %v; want not emailed", created.Emailed, err)
		}
	})
}

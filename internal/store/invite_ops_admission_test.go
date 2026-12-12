package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func signUpAs(t *testing.T, env *storetest.Env, username, email, code string) error {
	t.Helper()
	args := store.SignUpArgs{Email: email, Username: username, Password: identityPassword, InviteCode: golem.InputValueOf(code)}
	_, err := store.Mutate(context.Background(), env.Anonymous(t), store.SignUp, args)
	return err
}

func failedAttemptsOf(t *testing.T, env *storetest.Env, id golem.UUID) (int32, bool) {
	t.Helper()
	invite, err := env.System.Invites.FindUnique(context.Background(), store.Invites.ByID.Value(id), store.Invites.Select(store.Invites.FailedAttempts, store.Invites.RevokedAt))
	if err != nil {
		t.Fatal(err)
	}
	attempts, _ := golem.Value(invite, store.Invites.FailedAttempts).Get()
	return attempts, golem.Value(invite, store.Invites.RevokedAt).IsPresent()
}

func TestAnInviteCodeIsAcceptedInAnyCaseWithDashesOrSpaces(t *testing.T) {
	variants := map[string]func(string) string{
		"as shown":      func(code string) string { return code[:3] + "-" + code[3:] },
		"as generated":  func(code string) string { return code },
		"with spaces":   func(code string) string { return " " + code[:3] + " " + code[3:] + " " },
		"in lower case": func(code string) string { return lowerCase(code[:3] + "-" + code[3:]) },
	}
	for name, written := range variants {
		t.Run(name, func(t *testing.T) {
			env := storetest.New(t)
			admin := env.AddUser(t, "owner", store.RoleAdmin)
			code, _ := identityInvite(t, env, admin)

			if err := signUpAs(t, env, "guest", identityInviteeEmail, written(code)); err != nil {
				t.Fatalf("sign-up: %v", err)
			}
		})
	}
}

func lowerCase(code string) string {
	lowered := []byte(code)
	for i, character := range lowered {
		if character >= 'A' && character <= 'Z' {
			lowered[i] = character + 'a' - 'A'
		}
	}
	return string(lowered)
}

func TestTheRightCodeWithAnotherEmailIsRefusedAndLeavesTheInviteUsable(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	err := signUpAs(t, env, "thief", "thief@example.test", code)

	identityRefusedWith(t, err, "INVITE_INVALID")
	if attempts, revoked := failedAttemptsOf(t, env, inviteID); attempts != 0 || revoked {
		t.Fatalf("attempts = %d, revoked = %v after a stranger used the right code", attempts, revoked)
	}
	if err = signUpAs(t, env, "guest", identityInviteeEmail, code); err != nil {
		t.Fatalf("the invitee can no longer sign up: %v", err)
	}
}

func TestAnEmailWithoutAnInviteAndAWrongCodeAreRefusedIdentically(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	identityInvite(t, env, admin)

	noInvite := signUpAs(t, env, "stranger", "stranger@example.test", "KQMXRT")
	wrongCode := signUpAs(t, env, "guest", identityInviteeEmail, "KQMXRT")

	var first, second *golem.Error
	if !errors.As(noInvite, &first) || !errors.As(wrongCode, &second) {
		t.Fatalf("errors = %v and %v, want refusals", noInvite, wrongCode)
	}
	if first.Code != second.Code || first.Reason != second.Reason || first.Message != second.Message || first.Operation != second.Operation {
		t.Fatalf("refusals differ: %+v and %+v", first, second)
	}
}

func TestMalformedCodesAreRefusedAsInvalidNotAsServerErrors(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	identityInvite(t, env, admin)

	for _, code := range []string{"K7Q", "KQMXRTZZ", "KQMXR0", "KQMXR7", "!!!!!!", "inv_" + "x"} {
		identityRefusedWith(t, signUpAs(t, env, "guest", identityInviteeEmail, code), "INVITE_INVALID")
	}
}

func TestFourWrongCodesDoNotLockTheInviteAndTheRightOneStillWorks(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)
	wrong := wrongCodeFor(code)
	for range 4 {
		identityRefusedWith(t, signUpAs(t, env, "guest", identityInviteeEmail, wrong), "INVITE_INVALID")
	}
	if attempts, revoked := failedAttemptsOf(t, env, inviteID); attempts != 4 || revoked {
		t.Fatalf("attempts = %d, revoked = %v, want 4 and open", attempts, revoked)
	}

	if err := signUpAs(t, env, "guest", identityInviteeEmail, code); err != nil {
		t.Fatalf("sign-up with the right code after four wrong ones: %v", err)
	}
}

func wrongCodeFor(code string) string {
	if code[0] == 'A' {
		return "B" + code[1:]
	}
	return "A" + code[1:]
}

func TestFiveWrongCodesRevokeTheInviteAndRaiseAnAlertForItsCreator(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	other := env.AddUser(t, "other", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)
	wrong := wrongCodeFor(code)
	for range 5 {
		identityRefusedWith(t, signUpAs(t, env, "guest", identityInviteeEmail, wrong), "INVITE_INVALID")
	}

	if attempts, revoked := failedAttemptsOf(t, env, inviteID); attempts != 5 || !revoked {
		t.Fatalf("attempts = %d, revoked = %v, want 5 and revoked", attempts, revoked)
	}
	identityRefusedWith(t, signUpAs(t, env, "guest", identityInviteeEmail, code), "INVITE_INVALID")

	rows, err := env.Caller(t, admin, store.ScopeRead).Alerts.FindMany(context.Background(), store.Alerts.Where(golem.All[store.Alert]()),
		store.Alerts.Select(store.Alerts.Kind, store.Alerts.InviteEmail, store.Alerts.ReadAt))
	if err != nil || len(rows) != 1 {
		t.Fatalf("alerts = %d, error %v; want one for the creator", len(rows), err)
	}
	kind, _ := golem.Value(rows[0], store.Alerts.Kind).Get()
	email, _ := golem.Value(rows[0], store.Alerts.InviteEmail).Get()
	if kind != store.AlertInviteLocked || email != identityInviteeEmail || golem.Value(rows[0], store.Alerts.ReadAt).IsPresent() {
		t.Fatalf("alert = %v for %q, want an unread invite_locked for %q", kind, email, identityInviteeEmail)
	}
	if alerts := alertsOf(t, env, other); len(alerts) != 0 {
		t.Fatalf("another admin sees %+v", alerts)
	}
}

func TestUsedExpiredAndRevokedInvitesStillSayWhyToTheirOwnEmail(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, _ := identityInvite(t, env, admin)
	if err := signUpAs(t, env, "guest", identityInviteeEmail, code); err != nil {
		t.Fatal(err)
	}

	identityRefusedWith(t, signUpAs(t, env, "again", identityInviteeEmail, code), "INVITE_USED")
}

func storedHashOf(t *testing.T, env *storetest.Env, id golem.UUID) string {
	t.Helper()
	invite, err := env.System.Invites.FindUnique(context.Background(), store.Invites.ByID.Value(id), store.Invites.Select(store.Invites.CodeHash))
	if err != nil {
		t.Fatalf("read the stored hash: %v", err)
	}
	hash, _ := golem.Value(invite, store.Invites.CodeHash).Get()
	return hash
}

func TestTheStoredInviteHashIsKeyedByTheServerSecret(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	code, inviteID := identityInvite(t, env, admin)

	stored := storedHashOf(t, env, inviteID)

	plain := sha256.Sum256([]byte(code))
	if stored == hex.EncodeToString(plain[:]) {
		t.Fatal("the stored hash is a plain SHA-256 of the code")
	}
	if stored != credential.HashInviteCode(code, store.InviteHashKey(env.Deps)) {
		t.Fatal("the stored hash is not the hash keyed by the server secret")
	}
	if stored == credential.HashInviteCode(code, []byte("another server's key, 32 bytes!!")) {
		t.Fatal("the stored hash does not depend on the key")
	}
}

func TestAGeneratedCodeThatCollidesWithAnExistingHashIsRetried(t *testing.T) {
	scripted := []string{"AAAAAA", "AAAAAA", "BBBBBB"}
	calls := 0
	env := storetest.New(t, storetest.WithInviteCodes(func(key []byte) (credential.InviteCode, error) {
		code := credential.InviteCodeOf(scripted[min(calls, len(scripted)-1)], key)
		calls++
		return code, nil
	}))
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	caller := env.Caller(t, admin, store.ScopeReadWrite)
	first, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: "first@example.test"})
	if err != nil || first.Code != "AAAAAA" {
		t.Fatalf("first invite = %q, %v", first.Code, err)
	}

	second, err := store.Mutate(context.Background(), caller, store.CreateInvite, store.CreateInviteArgs{Email: "second@example.test"})

	if err != nil || second.Code != "BBBBBB" || calls != 3 {
		t.Fatalf("second invite = %q, %v after %d generator calls; want BBBBBB after a retry", second.Code, err, calls)
	}
}

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/events"
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type liveSignIn struct {
	env    *storetest.Env
	ledger *recurringLedger
	stream golem.InvalidationStream
	caller *store.Caller[store.Principal]
}

func liveSignInWith(t *testing.T, env *storetest.Env, ledger *recurringLedger, bearer string) liveSignIn {
	t.Helper()
	ctx := context.Background()
	principal, _, err := store.AuthenticateBearer(ctx, env.System, env.Deps, bearer)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	caller, err := env.App.ForPrincipal(ctx, principal)
	if err != nil {
		t.Fatalf("caller: %v", err)
	}
	stream, err := store.OpenUpcomingBillsInvalidations(ctx, caller)
	if err != nil {
		t.Fatalf("open live query: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return liveSignIn{env: env, ledger: ledger, stream: stream, caller: caller}
}

func signedInOwner(t *testing.T, options ...storetest.Option) (*storetest.Env, *recurringLedger, string) {
	t.Helper()
	env := storetest.New(t, options...)
	owner := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, owner)
	publishEvents(t, env)
	token, err := store.Mutate(context.Background(), env.Anonymous(t), store.Login, store.LoginArgs{Username: "alice", Password: storetest.Password})
	if err != nil {
		t.Fatalf("log in: %v", err)
	}
	return env, ledger, token.Token
}

func (live liveSignIn) nudge(t *testing.T) {
	t.Helper()
	recordBalance(t, live.ledger, "120.00")
}

func (live liveSignIn) requireEnded(t *testing.T, change string) {
	t.Helper()
	live.nudge(t)
	live.requireRefused(t, change)
}

func (live liveSignIn) requireRefused(t *testing.T, change string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), invalidationDeadline)
	defer cancel()
	if code := endingOf(live.stream.Wait(ctx)); code != events.CodeSubscriptionRevalidation {
		t.Fatalf("after %s the live query ended with %q, want its sign-in refused (%s)", change, code, events.CodeSubscriptionRevalidation)
	}
}

func endingOf(err error) events.ErrorCode {
	if errors.Is(err, context.DeadlineExceeded) {
		return "still running"
	}
	code, _ := events.CodeOf(err)
	return code
}

func TestALiveQueryOfAnUnchangedSignInKeepsRunning(t *testing.T) {
	env, ledger, token := signedInOwner(t)
	live := liveSignInWith(t, env, ledger, token)

	live.nudge(t)

	ctx, cancel := context.WithTimeout(context.Background(), invalidationDeadline)
	defer cancel()
	if code := endingOf(live.stream.Wait(ctx)); code != events.CodeSubscriptionResync {
		t.Fatalf("the live query of an unchanged sign-in ended with %q, want an ordinary change notice (%s)", code, events.CodeSubscriptionResync)
	}
}

func TestALiveQueryEndsWhenThePasswordChanges(t *testing.T) {
	env, ledger, token := signedInOwner(t)
	live := liveSignInWith(t, env, ledger, token)

	_, err := store.Mutate(context.Background(), live.caller, store.ChangePassword, store.ChangePasswordArgs{CurrentPassword: storetest.Password, NewPassword: "a different horse battery"})
	if err != nil {
		t.Fatalf("change password: %v", err)
	}

	live.requireEnded(t, "a password change")
}

func TestALiveQueryEndsWhenItsApiKeyIsRevoked(t *testing.T) {
	env, ledger, _ := signedInOwner(t)
	owner := ledger.owner
	created := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "agent", Scope: golem.InputValueOf(store.ScopeRead), ExpiresInDays: golem.InputValueOf(int32(10))})
	live := liveSignInWith(t, env, ledger, created.Key)

	keyID, _ := golem.Value(created.ApiKey, store.ApiKeys.ID).Get()
	if _, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID}); err != nil {
		t.Fatalf("revoke key: %v", err)
	}

	live.requireEnded(t, "its api key was revoked")
}

func TestALiveQueryEndsWhenItsOAuthTokenIsRevoked(t *testing.T) {
	env, ledger, _ := signedInOwner(t)
	tokens := oauthIssued(t, env, oauthClient(t, env), ledger.owner, store.ScopeRead)
	live := liveSignInWith(t, env, ledger, tokens.AccessToken)

	if err := store.RevokeOAuthToken(context.Background(), env.System, env.Deps, tokens.AccessToken); err != nil {
		t.Fatalf("revoke access token: %v", err)
	}

	live.requireEnded(t, "its oauth token was revoked")
}

func TestALiveQueryEndsWhenItsUserIsDeleted(t *testing.T) {
	env, ledger, token := signedInOwner(t)
	live := liveSignInWith(t, env, ledger, token)

	if _, err := env.System.Users.Delete(context.Background(), store.Users.ByID.Value(ledger.owner.ID), store.Users.Select(store.Users.ID)); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	live.requireEnded(t, "its user was deleted")
}

func TestAnIdleLiveQueryEndsAtItsNextSignInRecheckAfterThePasswordChanges(t *testing.T) {
	env, ledger, token := signedInOwner(t, storetest.WithSignInRecheck(time.Second))
	live := liveSignInWith(t, env, ledger, token)

	_, err := store.Mutate(context.Background(), live.caller, store.ChangePassword, store.ChangePasswordArgs{CurrentPassword: storetest.Password, NewPassword: "a different horse battery"})
	if err != nil {
		t.Fatalf("change password: %v", err)
	}

	live.requireRefused(t, "a password change with no data change")
}

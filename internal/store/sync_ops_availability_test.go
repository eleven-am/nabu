package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func availabilityOf(t *testing.T, env *storetest.Env, user storetest.TestUser, scope store.Scope) store.SyncAvailabilityResult {
	t.Helper()
	result, err := store.Query(context.Background(), env.Caller(t, user, scope), store.SyncAvailability, store.SyncAvailabilityArgs{})
	if err != nil {
		t.Fatalf("sync availability: %v", err)
	}
	return result
}

func TestSyncAvailabilityIsAvailableWithCredentialsAnActiveSessionAndNoRecentRun(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")

	result := availabilityOf(t, env, fixture.user, store.ScopeReadWrite)

	if result.State != store.SyncAvailable || result.AvailableAt != nil {
		t.Fatalf("availability = %+v, want available without a time", result)
	}
}

func TestSyncAvailabilityNamesEachBlockingState(t *testing.T) {
	env := newSyncEnv(t)
	bare := env.AddUser(t, "bare", store.RoleMember)
	if got := availabilityOf(t, env, bare, store.ScopeReadWrite).State; got != store.SyncNoCredentials {
		t.Fatalf("user without credentials: %q, want no_credentials", got)
	}

	fixture := newSyncFixture(t, env, "alice", "acc-1")
	if got := availabilityOf(t, env, fixture.user, store.ScopeRead).State; got != store.SyncReadOnly {
		t.Fatalf("read-scope caller: %q, want read_only", got)
	}

	if _, err := env.System.BankSessions.UpdateMany(context.Background(),
		store.BankSessions.UserID.Eq(fixture.user.ID), store.BankSessions.UpdateMany(store.BankSessions.Status.Set(store.SessionExpired))); err != nil {
		t.Fatalf("expire session: %v", err)
	}
	if got := availabilityOf(t, env, fixture.user, store.ScopeReadWrite).State; got != store.SyncNoActiveSession {
		t.Fatalf("user whose session expired: %q, want no_active_session", got)
	}
}

func TestSyncAvailabilityDuringCooldownReportsWhenItEnds(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	finishedAt := env.Clock.Now().Add(-5 * time.Minute)
	attentionRun(t, env, fixture.user, store.SyncSucceeded, finishedAt)

	result := availabilityOf(t, env, fixture.user, store.ScopeReadWrite)

	wantAt := finishedAt.Add(env.Deps.Policy.ManualCooldown)
	if result.State != store.SyncAvailabilityCooldown || result.AvailableAt == nil || !result.AvailableAt.Equal(wantAt) {
		t.Fatalf("availability = %+v, want cooldown until %s", result, wantAt)
	}

	env.Clock.Advance(env.Deps.Policy.ManualCooldown)
	if result := availabilityOf(t, env, fixture.user, store.ScopeReadWrite); result.State != store.SyncAvailable || result.AvailableAt != nil {
		t.Fatalf("availability after the cooldown = %+v, want available", result)
	}
}

func TestSyncAvailabilityAndRequestSyncShareOneDecision(t *testing.T) {
	env := newSyncEnv(t)
	bare := env.AddUser(t, "bare", store.RoleMember)
	if got := availabilityOf(t, env, bare, store.ScopeReadWrite).State; got != store.SyncNoCredentials {
		t.Fatalf("availability without credentials = %q, want no_credentials", got)
	}
	_, err := store.Mutate(context.Background(), env.Caller(t, bare, store.ScopeReadWrite), store.RequestSync, store.RequestSyncArgs{})
	if got := syncRefusalReason(t, err); got != "NO_CREDENTIALS" {
		t.Fatalf("request without credentials refused with %q, want NO_CREDENTIALS", got)
	}
	cooling := newSyncFixture(t, env, "cooling", "acc-1")
	attentionRun(t, env, cooling.user, store.SyncSucceeded, env.Clock.Now())
	expired := newSyncFixture(t, env, "expired", "acc-2")
	if _, err := env.System.BankSessions.UpdateMany(context.Background(),
		store.BankSessions.UserID.Eq(expired.user.ID), store.BankSessions.UpdateMany(store.BankSessions.Status.Set(store.SessionExpired))); err != nil {
		t.Fatalf("expire session: %v", err)
	}
	cases := []struct {
		name   string
		user   storetest.TestUser
		state  store.SyncAvailabilityState
		reason string
	}{
		{"no active session", expired.user, store.SyncNoActiveSession, "NO_ACTIVE_SESSION"},
		{"cooldown", cooling.user, store.SyncAvailabilityCooldown, "SYNC_COOLDOWN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := availabilityOf(t, env, c.user, store.ScopeReadWrite).State; got != c.state {
				t.Fatalf("availability = %q, want %q", got, c.state)
			}
			_, err := store.Mutate(context.Background(), env.Caller(t, c.user, store.ScopeReadWrite), store.RequestSync, store.RequestSyncArgs{})
			if got := syncRefusalReason(t, err); string(got) != c.reason {
				t.Fatalf("request refused with %q, want %q", got, c.reason)
			}
		})
	}
}

func TestSyncAvailabilityIgnoresAnotherUsersRuns(t *testing.T) {
	env := newSyncEnv(t)
	alice := newSyncFixture(t, env, "alice", "acc-1")
	bob := newSyncFixture(t, env, "bob", "acc-2")
	attentionRun(t, env, bob.user, store.SyncSucceeded, env.Clock.Now())

	if got := availabilityOf(t, env, alice.user, store.ScopeReadWrite).State; got != store.SyncAvailable {
		t.Fatalf("alice's availability = %q, want available despite bob's recent run", got)
	}
}

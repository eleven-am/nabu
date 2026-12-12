package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type connectionVerdict struct {
	state     store.ConnectionState
	isCurrent bool
	currentID golem.UUID
}

func connectionVerdicts(t *testing.T, env *storetest.Env, ids ...golem.UUID) map[golem.UUID]connectionVerdict {
	t.Helper()
	ctx := context.Background()
	flags, err := store.LoadBankSessionIsCurrent(ctx, ids, store.BankSessionFieldArgs{})
	if err != nil {
		t.Fatalf("load isCurrent: %v", err)
	}
	currents, err := store.LoadBankSessionCurrents(ctx, ids, store.BankSessionFieldArgs{})
	if err != nil {
		t.Fatalf("load currentSessionId: %v", err)
	}
	verdicts := make(map[golem.UUID]connectionVerdict, len(ids))
	for _, id := range ids {
		row, err := env.System.BankSessions.FindUnique(ctx, store.BankSessions.ByID.Value(id), store.BankSessions.Select(store.BankSessions.Status, store.BankSessions.ValidUntil))
		if err != nil {
			t.Fatalf("read session: %v", err)
		}
		state, err := store.BankSession{}.State(ctx, row, store.BankSessionFieldArgs{})
		if err != nil {
			t.Fatalf("state: %v", err)
		}
		verdicts[id] = connectionVerdict{state: state, isCurrent: flags[id], currentID: currents[id]}
	}
	return verdicts
}

func standingsBySession(t *testing.T, env *storetest.Env, user storetest.TestUser) map[golem.UUID]store.ConnectionStanding {
	t.Helper()
	standings, err := store.ConnectionStandings(context.Background(), env.Caller(t, user, store.ScopeRead))
	if err != nil {
		t.Fatalf("connection standings: %v", err)
	}
	bySession := make(map[golem.UUID]store.ConnectionStanding, len(standings))
	for _, standing := range standings {
		bySession[standing.SessionID] = standing
	}
	return bySession
}

func requireAgreement(t *testing.T, env *storetest.Env, user storetest.TestUser, id golem.UUID, want connectionVerdict) {
	t.Helper()
	if got := connectionVerdicts(t, env, id)[id]; got != want {
		t.Fatalf("fields of %s = %+v, want %+v", id, got, want)
	}
	standing := standingsBySession(t, env, user)[id]
	if standing.State != want.state || standing.IsCurrent != want.isCurrent {
		t.Fatalf("standing of %s = %s current %t, want %s current %t", id, standing.State, standing.IsCurrent, want.state, want.isCurrent)
	}
}

func TestConnectionEndingExactlyAtTheWarnWindowIsActiveEverywhere(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	id := addSession(t, env, alice, "Revolut", env.Clock.Now().Add(env.Deps.Policy.ConsentWarnWindow), store.SessionActive)
	justInside := addSession(t, env, alice, "Boursorama", env.Clock.Now().Add(env.Deps.Policy.ConsentWarnWindow-time.Second), store.SessionActive)

	requireAgreement(t, env, alice, id, connectionVerdict{state: store.ConnectionActive, isCurrent: true, currentID: id})
	requireAgreement(t, env, alice, justInside, connectionVerdict{state: store.ConnectionExpiring, isCurrent: true, currentID: justInside})
	items := attentionOf(t, env, alice)
	requireAttentionKinds(t, items, store.AttentionConsentExpiring)
	if got, _ := golem.Value(*items[0].BankSession, store.BankSessions.ID).Get(); got != justInside {
		t.Fatalf("attention flags %s, want only the connection inside the window", got)
	}
	tick(t, env)
	if readSession(t, env, id).Warned || !readSession(t, env, justInside).Warned {
		t.Fatalf("lifecycle warned at the boundary: %+v / %+v", readSession(t, env, id), readSession(t, env, justInside))
	}
}

func TestConnectionPastItsEndIsExpiredEverywhereBeforeItsStatusCatchesUp(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	id := addSession(t, env, alice, "Revolut", env.Clock.Now().Add(-time.Minute), store.SessionActive)

	requireAgreement(t, env, alice, id, connectionVerdict{state: store.ConnectionExpired, isCurrent: true, currentID: id})
	requireAttentionKinds(t, attentionOf(t, env, alice), store.AttentionConsentExpired)
}

func TestTheLiveConnectionOfABankIsItsCurrentOneEverywhere(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	lapsed := bankConnection(t, env, alice, "Revolut", store.SessionExpired, now.Add(-time.Hour))
	live := bankConnection(t, env, alice, "REVOLUT ", store.SessionActive, now.Add(48*time.Hour))
	replaced := bankConnection(t, env, alice, "Revolut", store.SessionReplaced, now.Add(90*24*time.Hour))

	requireAgreement(t, env, alice, live, connectionVerdict{state: store.ConnectionExpiring, isCurrent: true, currentID: live})
	requireAgreement(t, env, alice, lapsed, connectionVerdict{state: store.ConnectionExpired, isCurrent: false, currentID: live})
	requireAgreement(t, env, alice, replaced, connectionVerdict{state: store.ConnectionRevoked, isCurrent: false, currentID: live})
	items := attentionOf(t, env, alice)
	requireAttentionKinds(t, items, store.AttentionConsentExpiring)
	if got, _ := golem.Value(*items[0].BankSession, store.BankSessions.ID).Get(); got != live {
		t.Fatalf("attention flags %s, want the live connection %s", got, live)
	}
}

func TestTwoLiveConnectionsOfOneBankLeaveTheLaterEndingOneCurrent(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	older := bankConnection(t, env, alice, "Revolut", store.SessionActive, now.Add(24*time.Hour))
	newer := bankConnection(t, env, alice, "Revolut", store.SessionActive, now.Add(90*24*time.Hour))

	requireAgreement(t, env, alice, older, connectionVerdict{state: store.ConnectionExpiring, isCurrent: false, currentID: newer})
	requireAgreement(t, env, alice, newer, connectionVerdict{state: store.ConnectionActive, isCurrent: true, currentID: newer})
	requireAttentionKinds(t, attentionOf(t, env, alice))
	tick(t, env)
	if readSession(t, env, older).Warned {
		t.Fatal("the lifecycle warned about a connection that is not current for its bank")
	}
}

func TestConnectionsOfDifferentUsersNeverShareABank(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	now := env.Clock.Now()
	alices := bankConnection(t, env, alice, "Revolut", store.SessionActive, now.Add(24*time.Hour))
	bobs := bankConnection(t, env, bob, "Revolut", store.SessionActive, now.Add(90*24*time.Hour))

	verdicts := connectionVerdicts(t, env, alices, bobs)
	if !verdicts[alices].isCurrent || !verdicts[bobs].isCurrent {
		t.Fatalf("verdicts = %+v, want each user's connection current", verdicts)
	}
	if _, seen := standingsBySession(t, env, alice)[bobs]; seen {
		t.Fatal("alice's standings include bob's connection")
	}
}

type bankAccessFields struct {
	State      store.ConnectionState
	ValidUntil time.Time
	Changes    []time.Time
}

func bankAccessOf(t *testing.T, ids ...golem.UUID) map[golem.UUID]bankAccessFields {
	t.Helper()
	ctx := context.Background()
	states, err := store.LoadBankSessionBankStates(ctx, ids, store.BankSessionFieldArgs{})
	if err != nil {
		t.Fatal(err)
	}
	validUntils, err := store.LoadBankSessionBankValidUntils(ctx, ids, store.BankSessionFieldArgs{})
	if err != nil {
		t.Fatal(err)
	}
	changes, err := store.LoadBankSessionBankStateChanges(ctx, ids, store.BankSessionFieldArgs{})
	if err != nil {
		t.Fatal(err)
	}
	access := make(map[golem.UUID]bankAccessFields, len(ids))
	for _, id := range ids {
		access[id] = bankAccessFields{State: states[id], ValidUntil: validUntils[id], Changes: changes[id]}
	}
	return access
}

func TestEverySessionOfABankCarriesTheAccessOfItsCurrentConnection(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	liveUntil := now.Add(90 * 24 * time.Hour).Truncate(time.Second)
	lapsed := bankConnection(t, env, alice, "Revolut", store.SessionExpired, now.Add(-time.Hour))
	live := bankConnection(t, env, alice, "REVOLUT ", store.SessionActive, liveUntil)
	other := bankConnection(t, env, alice, "Boursorama", store.SessionExpired, now.Add(-time.Hour))

	access := bankAccessOf(t, lapsed, live, other)

	turnsExpiring := liveUntil.Add(-72 * time.Hour)
	for _, id := range []golem.UUID{lapsed, live} {
		got := access[id]
		if got.State != store.ConnectionActive || !got.ValidUntil.Equal(liveUntil) || len(got.Changes) != 2 || !got.Changes[0].Equal(turnsExpiring) || !got.Changes[1].Equal(liveUntil) {
			t.Fatalf("access of Revolut session %s = %+v, want active until %s, turning expiring at %s and expired at %s", id, got, liveUntil, turnsExpiring, liveUntil)
		}
	}
	if got := access[other]; got.State != store.ConnectionExpired || len(got.Changes) != 0 {
		t.Fatalf("access of another bank = %+v, want its own expired connection with no further change", got)
	}
}

func TestAnExpiringBankAccessChangesWhenItsConsentRunsOut(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	until := env.Clock.Now().Add(24 * time.Hour).Truncate(time.Second)
	expiring := bankConnection(t, env, alice, "Revolut", store.SessionActive, until)

	access := bankAccessOf(t, expiring)

	if got := access[expiring]; got.State != store.ConnectionExpiring || len(got.Changes) != 1 || !got.Changes[0].Equal(until) {
		t.Fatalf("access = %+v, want expiring and turning expired at %s", got, until)
	}
}

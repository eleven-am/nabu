package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const noticeSettle = 300 * time.Millisecond

func addSession(t *testing.T, env *storetest.Env, owner storetest.TestUser, bank string, validUntil time.Time, status store.SessionStatus) golem.UUID {
	t.Helper()
	row, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID),
		store.BankSessions.ExternalSessionID.Create("session-"+bank+"-"+owner.Username),
		store.BankSessions.AspspName.Create(bank),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.Status.Create(status),
		store.BankSessions.ValidUntil.Create(validUntil),
	), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session for %s: %v", bank, err)
	}
	id, _ := golem.Value(row, store.BankSessions.ID).Get()
	return id
}

type sessionState struct {
	Status store.SessionStatus
	Warned bool
}

func readSession(t *testing.T, env *storetest.Env, id golem.UUID) sessionState {
	t.Helper()
	row, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(id),
		store.BankSessions.Select(store.BankSessions.Status, store.BankSessions.ExpiryWarnedAt))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	status, _ := golem.Value(row, store.BankSessions.Status).Get()
	_, warned := golem.Value(row, store.BankSessions.ExpiryWarnedAt).Get()
	return sessionState{Status: status, Warned: warned}
}

func tick(t *testing.T, env *storetest.Env) {
	t.Helper()
	if err := store.TransitionSessionExpiry(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("transition session expiry: %v", err)
	}
}

func awaitNotices(t *testing.T, env *storetest.Env, want int) []storetest.Notice {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(env.Notices()) < want {
		if time.Now().After(deadline) {
			t.Fatalf("received %d notices, want %d", len(env.Notices()), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(noticeSettle)
	notices := env.Notices()
	if len(notices) != want {
		t.Fatalf("received %d notices %+v, want exactly %d", len(notices), notices, want)
	}
	return notices
}

func TestLapsedSessionIsExpiredWithOneNotice(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	id := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(-time.Minute), store.SessionActive)

	tick(t, env)
	tick(t, env)

	if got := readSession(t, env, id).Status; got != store.SessionExpired {
		t.Fatalf("status = %q, want expired", got)
	}
	notices := awaitNotices(t, env, 1)
	if notices[0].Title != "Bank connection expired" || !strings.Contains(notices[0].Message, "Boursorama") {
		t.Fatalf("notice = %+v, want the expiry notice naming the bank", notices[0])
	}
}

func TestSessionExpiringExactlyNowIsExpired(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	id := addSession(t, env, owner, "Boursorama", env.Clock.Now(), store.SessionActive)

	tick(t, env)

	if got := readSession(t, env, id).Status; got != store.SessionExpired {
		t.Fatalf("status = %q, want expired when valid_until equals now", got)
	}
}

func TestExpiryWarningSentOncePerSession(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	id := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(48*time.Hour), store.SessionActive)

	for range 4 {
		tick(t, env)
		env.Clock.Advance(time.Hour)
	}

	state := readSession(t, env, id)
	if state.Status != store.SessionActive || !state.Warned {
		t.Fatalf("session = %+v, want active and warned", state)
	}
	notices := awaitNotices(t, env, 1)
	if notices[0].Title != "Bank connection expiring soon" || !strings.Contains(notices[0].Message, "Boursorama") {
		t.Fatalf("notice = %+v, want the expiring-soon notice naming the bank", notices[0])
	}
}

func TestSessionOutsideWarnWindowIsLeftAlone(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	id := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(73*time.Hour), store.SessionActive)

	tick(t, env)

	if state := readSession(t, env, id); state.Status != store.SessionActive || state.Warned {
		t.Fatalf("session = %+v, want active and not warned", state)
	}
	awaitNotices(t, env, 0)
}

func TestSessionExpiringAfterWarningGetsExpiryNoticeToo(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	id := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(48*time.Hour), store.SessionActive)

	tick(t, env)
	awaitNotices(t, env, 1)
	env.Clock.Advance(49 * time.Hour)
	tick(t, env)

	if got := readSession(t, env, id).Status; got != store.SessionExpired {
		t.Fatalf("status = %q, want expired", got)
	}
	notices := awaitNotices(t, env, 2)
	if notices[0].Title != "Bank connection expiring soon" || notices[1].Title != "Bank connection expired" {
		t.Fatalf("notices = %+v, want expiring soon then expired", notices)
	}
}

func TestNotificationsDisabledStillTransitionsWithoutNotices(t *testing.T) {
	env := storetest.New(t)
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	lapsed := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(-time.Hour), store.SessionActive)
	expiring := addSession(t, env, owner, "Qonto", env.Clock.Now().Add(24*time.Hour), store.SessionActive)

	tick(t, env)

	if got := readSession(t, env, lapsed).Status; got != store.SessionExpired {
		t.Fatalf("lapsed status = %q, want expired", got)
	}
	if state := readSession(t, env, expiring); state.Status != store.SessionActive || !state.Warned {
		t.Fatalf("expiring session = %+v, want active and warned", state)
	}
	awaitNotices(t, env, 0)
}

func TestInactiveSessionsAreNeverTransitioned(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	revoked := addSession(t, env, owner, "Boursorama", env.Clock.Now().Add(-time.Hour), store.SessionRevoked)
	replaced := addSession(t, env, owner, "Qonto", env.Clock.Now().Add(24*time.Hour), store.SessionReplaced)
	expired := addSession(t, env, owner, "N26", env.Clock.Now().Add(-time.Hour), store.SessionExpired)

	tick(t, env)

	for name, want := range map[string]struct {
		id     golem.UUID
		status store.SessionStatus
	}{
		"revoked":  {revoked, store.SessionRevoked},
		"replaced": {replaced, store.SessionReplaced},
		"expired":  {expired, store.SessionExpired},
	} {
		if state := readSession(t, env, want.id); state.Status != want.status || state.Warned {
			t.Fatalf("%s session = %+v, want unchanged %q and not warned", name, state, want.status)
		}
	}
	awaitNotices(t, env, 0)
}

func TestEveryUsersLapsedSessionIsExpiredWithOnlyTheOperatorNotified(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceSession := addSession(t, env, alice, "Boursorama", env.Clock.Now().Add(-time.Hour), store.SessionActive)
	bobSession := addSession(t, env, bob, "Qonto", env.Clock.Now().Add(-time.Hour), store.SessionActive)

	tick(t, env)

	for _, id := range []golem.UUID{aliceSession, bobSession} {
		if got := readSession(t, env, id).Status; got != store.SessionExpired {
			t.Fatalf("status = %q, want expired", got)
		}
	}
	notices := awaitNotices(t, env, 1)
	if !strings.Contains(notices[0].Message, "Boursorama") {
		t.Fatalf("notices = %+v, want only the operator's Boursorama notice", notices)
	}
}

func TestOnlyTheOperatorsExpiringSessionSendsANotice(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	operator := env.AddUser(t, "owner", store.RoleAdmin)
	member := env.AddUser(t, "bob", store.RoleMember)
	operatorSession := addSession(t, env, operator, "Boursorama", env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	memberSession := addSession(t, env, member, "Qonto", env.Clock.Now().Add(24*time.Hour), store.SessionActive)

	tick(t, env)

	for _, id := range []golem.UUID{operatorSession, memberSession} {
		if state := readSession(t, env, id); state.Status != store.SessionActive || !state.Warned {
			t.Fatalf("session = %+v, want active and warned", state)
		}
	}
	notices := awaitNotices(t, env, 1)
	if !strings.Contains(notices[0].Message, "Boursorama") {
		t.Fatalf("notices = %+v, want only the operator's Boursorama notice", notices)
	}
}

func TestReplacedConnectionGetsNoExpiryWarning(t *testing.T) {
	env := storetest.New(t, storetest.WithNotifications())
	env.StartWorker(t)
	owner := env.AddUser(t, "alice", store.RoleAdmin)
	old := bankConnection(t, env, owner, "Boursorama", store.SessionActive, env.Clock.Now().Add(48*time.Hour))
	bankConnection(t, env, owner, "Boursorama", store.SessionActive, env.Clock.Now().Add(90*24*time.Hour))

	tick(t, env)

	if state := readSession(t, env, old); state.Warned {
		t.Fatalf("replaced connection = %+v, want no warning", state)
	}
	awaitNotices(t, env, 0)
}

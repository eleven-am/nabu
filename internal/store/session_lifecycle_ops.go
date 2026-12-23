package store

import (
	"context"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

const sessionTransitionPage = 500

// TransitionSessionExpiry runs the periodic bank-session expiry pass for the System in
// one transaction. Active sessions past their validity are marked expired, and
// sessions inside the warning window that are their bank's current connection are
// marked warned. Each transition enqueues a notification, deduplicated per session,
// only for administrator owners and only when notifications are enabled. At most 500
// sessions of each kind are handled per run.
func TransitionSessionExpiry(ctx context.Context, system System[Principal], deps Dependencies) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		now := deps.Now()
		notices, err := operatorNoticesOf(ctx, tx, deps)
		if err != nil {
			return err
		}
		if err := expireLapsedSessions(ctx, tx, notices, now); err != nil {
			return err
		}
		return warnExpiringSessions(ctx, tx, deps, notices, now)
	})
}

// expireLapsedSessions marks active sessions whose validity has passed as expired and
// enqueues an operator notice for each.
func expireLapsedSessions(ctx context.Context, tx *SystemTx[Principal], notices operatorNotices, now time.Time) error {
	lapsed, err := tx.BankSessions.FindMany(ctx,
		BankSessions.Where(lapsedActiveSession(now)),
		BankSessions.OrderBy(BankSessions.ValidUntil.Asc()),
		BankSessions.Take(sessionTransitionPage),
		BankSessions.Select(BankSessions.ID, BankSessions.UserID, BankSessions.AspspName),
	)
	if err != nil {
		return err
	}
	for _, session := range lapsed {
		subject, err := sessionSubjectOf(session)
		if err != nil {
			return err
		}
		if _, err := tx.BankSessions.Update(ctx, BankSessions.ByID.Value(subject.id),
			BankSessions.Update(BankSessions.Status.Set(SessionExpired))); err != nil {
			return err
		}
		notice := NotifyPayload{
			Title:   "Bank connection expired",
			Message: fmt.Sprintf("Your %s connection has expired. Reconnect it to resume syncing.", subject.bank),
		}
		if err := notices.enqueue(ctx, tx, subject.owner, notice, "notify:expired:"+subject.id.String()); err != nil {
			return err
		}
	}
	return nil
}

// revokeSession marks the session revoked and ends its validity now, when it is still
// active.
func revokeSession(ctx context.Context, system System[Principal], deps Dependencies, sessionID golem.UUID) error {
	_, err := system.BankSessions.UpdateMany(ctx,
		BankSessions.ID.Eq(sessionID).And(BankSessions.Status.Eq(SessionActive)),
		BankSessions.UpdateMany(BankSessions.Status.Set(SessionRevoked), BankSessions.ValidUntil.Set(deps.Now())),
	)
	return err
}

// warnExpiringSessions stamps each not-yet-warned session that is about to expire and
// is current for its bank, and enqueues an operator notice for it.
func warnExpiringSessions(ctx context.Context, tx *SystemTx[Principal], deps Dependencies, notices operatorNotices, now time.Time) error {
	expiring, err := tx.BankSessions.FindMany(ctx,
		BankSessions.Where(expiringSession(now, deps.Policy.ConsentWarnWindow).And(BankSessions.ExpiryWarnedAt.IsNull())),
		BankSessions.OrderBy(BankSessions.ValidUntil.Asc()),
		BankSessions.Take(sessionTransitionPage),
		BankSessions.Select(BankSessions.ID, BankSessions.UserID, BankSessions.AspspName, BankSessions.ValidUntil),
	)
	if err != nil {
		return err
	}
	currents, err := currentsAmongOwnersOf(ctx, tx, expiring, now)
	if err != nil {
		return err
	}
	for _, session := range expiring {
		subject, err := sessionSubjectOf(session)
		if err != nil {
			return err
		}
		if !currents.isCurrent(subject.id) {
			continue
		}
		validUntil, ok := golem.Value(session, BankSessions.ValidUntil).Get()
		if !ok {
			return errSessionFieldMissing("valid_until")
		}
		if _, err := tx.BankSessions.Update(ctx, BankSessions.ByID.Value(subject.id),
			BankSessions.Update(BankSessions.ExpiryWarnedAt.Set(now))); err != nil {
			return err
		}
		notice := NotifyPayload{
			Title:   "Bank connection expiring soon",
			Message: fmt.Sprintf("Your %s connection expires on %s. Reconnect it before then to keep syncing.", subject.bank, validUntil.In(deps.Zone).Format("2006-01-02")),
		}
		if err := notices.enqueue(ctx, tx, subject.owner, notice, "notify:expiring:"+subject.id.String()); err != nil {
			return err
		}
	}
	return nil
}

// currentsAmongOwnersOf determines which session is the current connection of each bank
// for the owners of the given sessions.
func currentsAmongOwnersOf(ctx context.Context, tx *SystemTx[Principal], sessions []golem.Row[BankSession], now time.Time) (bankCurrents, error) {
	owners := make([]golem.UUID, 0, len(sessions))
	for _, session := range sessions {
		userID, ok := golem.Value(session, BankSessions.UserID).Get()
		if !ok {
			return nil, errSessionFieldMissing("user_id")
		}
		owners = append(owners, userID)
	}
	connections, err := connectionsOfOwners(ctx, tx.BankSessions, owners)
	if err != nil {
		return nil, err
	}
	return currentOfEachBank(connections, now), nil
}

// sessionSubject is the identity of a bank session: id, owner and bank name.
type sessionSubject struct {
	id    golem.UUID
	owner golem.UUID
	bank  string
}

// sessionSubjectOf reads a session's id, owner and bank name from a row.
func sessionSubjectOf(session golem.Row[BankSession]) (sessionSubject, error) {
	id, ok := golem.Value(session, BankSessions.ID).Get()
	if !ok {
		return sessionSubject{}, errSessionFieldMissing("id")
	}
	owner, ok := golem.Value(session, BankSessions.UserID).Get()
	if !ok {
		return sessionSubject{}, errSessionFieldMissing("user_id")
	}
	bank, ok := golem.Value(session, BankSessions.AspspName).Get()
	if !ok {
		return sessionSubject{}, errSessionFieldMissing("aspsp_name")
	}
	return sessionSubject{id: id, owner: owner, bank: bank}, nil
}

// errSessionFieldMissing reports a session row missing a selected column.
func errSessionFieldMissing(field string) error {
	return fmt.Errorf("bank session row does not carry %s", field)
}

// operatorNotices delivers notifications to administrators only.
type operatorNotices struct {
	deps      Dependencies
	operators map[golem.UUID]struct{}
}

// operatorNoticesOf loads the administrator ids; with notifications disabled the set
// stays empty.
func operatorNoticesOf(ctx context.Context, tx *SystemTx[Principal], deps Dependencies) (operatorNotices, error) {
	notices := operatorNotices{deps: deps, operators: map[golem.UUID]struct{}{}}
	if !deps.Notifications {
		return notices, nil
	}
	admins, err := tx.Users.FindMany(ctx, Users.Where(Users.Role.Eq(RoleAdmin)), Users.Select(Users.ID))
	if err != nil {
		return operatorNotices{}, err
	}
	for _, admin := range admins {
		id, ok := golem.Value(admin, Users.ID).Get()
		if !ok {
			return operatorNotices{}, fmt.Errorf("user row does not carry id")
		}
		notices.operators[id] = struct{}{}
	}
	return notices, nil
}

// enqueue queues the notification for the owner when the owner is an administrator,
// de-duplicating on the key; otherwise it does nothing.
func (n operatorNotices) enqueue(ctx context.Context, tx *SystemTx[Principal], owner golem.UUID, payload NotifyPayload, dedupeKey string) error {
	if _, operator := n.operators[owner]; !operator {
		return nil
	}
	pending, err := n.deps.NotifyJob.New(payload, queue.Dedupe(dedupeKey))
	if err != nil {
		return err
	}
	_, err = tx.Enqueue(ctx, pending)
	return err
}

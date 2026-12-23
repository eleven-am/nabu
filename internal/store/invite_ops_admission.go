package store

import (
	"context"
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/credential"
)

// maxFailedInviteAttempts is the number of wrong codes after which an open invite is revoked.
const maxFailedInviteAttempts = 5

// invitation is the outcome of admission: inviteID names the invite that admits the registration, or
// refused holds the refusal to return.
type invitation struct {
	inviteID golem.UUID
	refused  error
}

// openInvite is an invite that is not used, not revoked and not expired: its ID, the user who created
// it, the email it is for and the hash of its code.
type openInvite struct {
	id        golem.UUID
	createdBy golem.UUID
	email     string
	codeHash  string
}

// admitInvite decides within the caller's transaction whether a registration may proceed on its invite
// code. It returns the admitting invite or a refusal, and an error for storage failures, an unknown application date, or an inconsistent invite state (an invite found open that was not among the open invites).
//   - No code: refused as invite required. Nothing is recorded.
//   - A well-formed code whose hash equals the hash of an open invite for the registering email:
//     admitted with that invite. Nothing is recorded.
//   - A well-formed code whose hash matches an invite of that email that is no longer open: refused as
//     invalid when it was revoked, as used when it was used, as expired when it expired. Nothing is
//     recorded, so reusing a used, expired or revoked code never counts as a wrong code.
//   - Any other code, including one that is malformed or matches no invite of that email: refused as
//     invalid, and a wrong code is recorded against every open invite for that email (recordWrongCode).
//     When that email has no open invite nothing is recorded.
func admitInvite(ctx context.Context, system *SystemTx[Principal], deps Dependencies, pending registration) (invitation, error) {
	if pending.inviteCode == "" {
		return invitation{refused: refuseInviteRequired(nil)}, nil
	}
	now := deps.Now()
	open, err := openInvitesFor(ctx, system, now, pending.email)
	if err != nil {
		return invitation{}, err
	}
	if code, valid := credential.NormalizeInviteCode(pending.inviteCode); valid {
		hash := credential.HashInviteCode(code, InviteHashKey(deps))
		for _, candidate := range open {
			if candidate.codeHash == hash {
				return invitation{inviteID: candidate.id}, nil
			}
		}
		closed, err := closedInviteRefusal(ctx, system, now, pending.email, hash)
		if err != nil || closed != nil {
			return invitation{refused: closed}, err
		}
	}
	today, err := deps.ApplicationToday()
	if err != nil {
		return invitation{}, err
	}
	if err = recordWrongCode(ctx, system, now, today, open); err != nil {
		return invitation{}, err
	}
	return invitation{refused: refuseInviteInvalid(nil)}, nil
}

// openInvitesFor returns the invites for email that are open at now: not used, not revoked and
// expiring after now. The email is compared with the default comparison.
func openInvitesFor(ctx context.Context, system *SystemTx[Principal], now time.Time, email string) ([]openInvite, error) {
	rows, err := system.Invites.FindMany(ctx,
		Invites.Where(Invites.Email.Compare(golem.DefaultComparison()).Eq(email).And(openInvites(now))),
		Invites.Select(Invites.ID, Invites.CreatedBy, Invites.Email, Invites.CodeHash),
	)
	if err != nil {
		return nil, err
	}
	invites := make([]openInvite, 0, len(rows))
	for _, row := range rows {
		id, idOK := golem.Value(row, Invites.ID).Get()
		createdBy, creatorOK := golem.Value(row, Invites.CreatedBy).Get()
		address, emailOK := golem.Value(row, Invites.Email).Get()
		hash, hashOK := golem.Value(row, Invites.CodeHash).Get()
		if !idOK || !creatorOK || !emailOK || !hashOK {
			return nil, errIncompleteRow
		}
		invites = append(invites, openInvite{id: id, createdBy: createdBy, email: address, codeHash: hash})
	}
	return invites, nil
}

// closedInviteRefusal returns the refusal for an invite of email whose code hash is hash that is no
// longer open: invalid if it was revoked, used if it was used, expired if it expired, checked in that
// order. When no such invite exists it returns no refusal. It fails if the invite is in fact open,
// which would mean it was missing from the open invites.
func closedInviteRefusal(ctx context.Context, system *SystemTx[Principal], now time.Time, email, hash string) (error, error) {
	invite, found, err := system.Invites.FindFirst(ctx,
		Invites.Where(Invites.CodeHash.Eq(hash).And(Invites.Email.Compare(golem.DefaultComparison()).Eq(email))),
		Invites.Select(Invites.ExpiresAt, Invites.UsedAt, Invites.RevokedAt),
	)
	if err != nil || !found {
		return nil, err
	}
	expiresAt, _ := golem.Value(invite, Invites.ExpiresAt).Get()
	switch {
	case golem.Value(invite, Invites.RevokedAt).IsPresent():
		return refuseInviteInvalid(nil), nil
	case golem.Value(invite, Invites.UsedAt).IsPresent():
		return refuseInviteUsed(nil), nil
	case !expiresAt.After(now):
		return refuseInviteExpired(nil), nil
	default:
		return nil, errors.New("an open invite was not among the open invites")
	}
}

// recordWrongCode counts one wrong code against each of the open invites. Each invite's failed attempt
// count goes up by one. An invite that then has at least maxFailedInviteAttempts (5) failures and is
// not yet revoked is revoked at now, which locks it. For each invite locked by this call an invite-
// locked alert is raised for the user who created it, so the alert is raised once per lockout.
func recordWrongCode(ctx context.Context, system *SystemTx[Principal], now time.Time, today golem.Date, open []openInvite) error {
	for _, invite := range open {
		if _, err := system.Invites.UpdateMany(ctx, Invites.ID.Eq(invite.id), Invites.UpdateMany(Invites.System().FailedAttempts.Increment(1))); err != nil {
			return err
		}
		locked, err := system.Invites.UpdateMany(ctx,
			Invites.ID.Eq(invite.id).And(Invites.FailedAttempts.GTE(maxFailedInviteAttempts)).And(Invites.RevokedAt.IsNull()),
			Invites.UpdateMany(Invites.RevokedAt.Set(now)),
		)
		if err != nil {
			return err
		}
		if locked == 1 {
			if err = raiseInviteLockedAlert(ctx, system, today, invite); err != nil {
				return err
			}
		}
	}
	return nil
}

// raiseInviteLockedAlert creates an invite-locked alert for the creator of invite, naming the invite's
// email and dated today.
func raiseInviteLockedAlert(ctx context.Context, system *SystemTx[Principal], today golem.Date, invite openInvite) error {
	return createAlert(ctx, system.Alerts, inviteLockedDraft(invite.createdBy, invite.email, today))
}

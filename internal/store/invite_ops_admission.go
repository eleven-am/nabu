package store

import (
	"context"
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/credential"
)

const maxFailedInviteAttempts = 5

type invitation struct {
	inviteID golem.UUID
	refused  error
}

type openInvite struct {
	id        golem.UUID
	createdBy golem.UUID
	email     string
	codeHash  string
}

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

func raiseInviteLockedAlert(ctx context.Context, system *SystemTx[Principal], today golem.Date, invite openInvite) error {
	return createAlert(ctx, system.Alerts, inviteLockedDraft(invite.createdBy, invite.email, today))
}

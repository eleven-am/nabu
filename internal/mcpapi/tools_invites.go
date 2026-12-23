package mcpapi

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const maxListedInvites = 100

type inviteView struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
	Used      bool   `json:"used"`
	Revoked   bool   `json:"revoked"`
}

type listInvitesInput struct{}

type listInvitesOutput struct {
	Invites []inviteView `json:"invites"`
}

type revokeInviteInput struct {
	ID string `json:"id" jsonschema:"id of the invite, from list_invites"`
}

type revokeInviteOutput struct {
	Invite inviteView `json:"invite"`
}

func (s *server) addInviteTools() {
	register(s, toolSpec{name: "list_invites", description: "List the invites created by the administrator."}, listInvites)
	register(s, toolSpec{name: "revoke_invite", description: "Revoke an invite so it can no longer be used. Administrators only; needs a read_write credential.", write: true}, revokeInvite)
}

func listInvites(ctx context.Context, caller *store.Caller[store.Principal], _ listInvitesInput) (listInvitesOutput, error) {
	rows, err := caller.Invites.FindMany(ctx,
		store.Invites.Where(golem.All[store.Invite]()),
		store.Invites.Select(inviteColumns()...),
		store.Invites.OrderBy(store.Invites.CreatedAt.Desc(), store.Invites.ID.Desc()),
		store.Invites.Take(maxListedInvites),
	)
	if err != nil {
		return listInvitesOutput{}, err
	}
	invites := make([]inviteView, 0, len(rows))
	for _, row := range rows {
		invite, err := inviteViewOf(row)
		if err != nil {
			return listInvitesOutput{}, err
		}
		invites = append(invites, invite)
	}
	return listInvitesOutput{Invites: invites}, nil
}

func revokeInvite(ctx context.Context, caller *store.Caller[store.Principal], input revokeInviteInput) (revokeInviteOutput, error) {
	id, err := parseID("revoke_invite", "id", input.ID)
	if err != nil {
		return revokeInviteOutput{}, err
	}
	row, err := store.Mutate(ctx, caller, store.RevokeInvite, store.RevokeInviteArgs{ID: id})
	if err != nil {
		return revokeInviteOutput{}, err
	}
	invite, err := inviteViewOf(row)
	if err != nil {
		return revokeInviteOutput{}, err
	}
	return revokeInviteOutput{Invite: invite}, nil
}

func inviteColumns() []golem.Selection[store.Invite] {
	return []golem.Selection[store.Invite]{
		store.Invites.ID, store.Invites.Email, store.Invites.CreatedAt, store.Invites.ExpiresAt,
		store.Invites.UsedBy, store.Invites.RevokedAt,
	}
}

func inviteViewOf(row golem.Row[store.Invite]) (inviteView, error) {
	reader := readerOf(row)
	view := inviteView{
		ID:        read(reader, store.Invites.ID).String(),
		Email:     readInviteEmail(reader),
		CreatedAt: read(reader, store.Invites.CreatedAt).UTC().Format(time.RFC3339),
		ExpiresAt: read(reader, store.Invites.ExpiresAt).UTC().Format(time.RFC3339),
	}
	_, view.Used = readOptional(reader, store.Invites.UsedBy)
	_, view.Revoked = readOptional(reader, store.Invites.RevokedAt)
	return view, reader.err()
}

func readInviteEmail(reader *rowReader[store.Invite]) string {
	email, _ := readOptional(reader, store.Invites.Email)
	return email
}

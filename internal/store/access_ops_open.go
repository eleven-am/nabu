package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const accessListRevision = "created-at-desc-id-asc-1"

type OpenInvitesArgs struct{}

type ActiveApiKeysArgs struct{}

type ActiveOAuthGrantsArgs struct{}

func openInvites(now time.Time) golem.Predicate[Invite] {
	return golem.And(Invites.UsedAt.IsNull(), Invites.RevokedAt.IsNull(), Invites.ExpiresAt.GT(now))
}

var (
	invitesNewestFirst = rowKeyset[Invite, time.Time]{
		operation: "openInvites",
		leading:   Invites.CreatedAt,
		id:        Invites.ID,
		order:     Invites.OrderBy(Invites.CreatedAt.Desc(), Invites.ID.Asc()),
		text:      timeText,
	}
	apiKeysNewestFirst = rowKeyset[ApiKey, time.Time]{
		operation: "activeApiKeys",
		leading:   ApiKeys.CreatedAt,
		id:        ApiKeys.ID,
		order:     ApiKeys.OrderBy(ApiKeys.CreatedAt.Desc(), ApiKeys.ID.Asc()),
		text:      timeText,
	}
	grantsNewestFirst = rowKeyset[OAuthGrant, time.Time]{
		operation: "activeOAuthGrants",
		leading:   OAuthGrants.CreatedAt,
		id:        OAuthGrants.ID,
		order:     OAuthGrants.OrderBy(OAuthGrants.CreatedAt.Desc(), OAuthGrants.ID.Asc()),
		text:      timeText,
	}
)

func OpenInvites(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[OpenInvitesArgs]) (golem.PageBatch[golem.Row[Invite]], error) {
	deps, err := installed()
	if err != nil {
		return golem.PageBatch[golem.Row[Invite]]{}, err
	}
	return invitesNewestFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[Invite]) ([]golem.Row[Invite], error) {
		return caller.Invites.FindMany(ctx, append(options, Invites.Where(openInvites(deps.Now())), Invites.Select(Invites.ID, Invites.CreatedAt))...)
	})
}

func ActiveApiKeys(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[ActiveApiKeysArgs]) (golem.PageBatch[golem.Row[ApiKey]], error) {
	return apiKeysNewestFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[ApiKey]) ([]golem.Row[ApiKey], error) {
		return caller.ApiKeys.FindMany(ctx, append(options, ApiKeys.Where(ApiKeys.RevokedAt.IsNull()), ApiKeys.Select(ApiKeys.ID, ApiKeys.CreatedAt))...)
	})
}

func ActiveOAuthGrants(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[ActiveOAuthGrantsArgs]) (golem.PageBatch[golem.Row[OAuthGrant]], error) {
	return grantsNewestFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[OAuthGrant]) ([]golem.Row[OAuthGrant], error) {
		return caller.OAuthGrants.FindMany(ctx, append(options, OAuthGrants.Where(OAuthGrants.RevokedAt.IsNull()), OAuthGrants.Select(OAuthGrants.ID, OAuthGrants.CreatedAt))...)
	})
}

func WatchOwnInvites(_ context.Context, actor Actor, _ OpenInvitesArgs) (golem.Predicate[Invite], error) {
	return Invites.CreatedBy.Eq(actor.UserID), nil
}

func WatchOwnApiKeys(_ context.Context, actor Actor, _ ActiveApiKeysArgs) (golem.Predicate[ApiKey], error) {
	return ApiKeys.UserID.Eq(actor.UserID), nil
}

func WatchOwnOAuthGrants(_ context.Context, actor Actor, _ ActiveOAuthGrantsArgs) (golem.Predicate[OAuthGrant], error) {
	return OAuthGrants.UserID.Eq(actor.UserID), nil
}

package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func OpenRecurringViewInvalidations(ctx context.Context, caller *Caller[Principal], show RecurringShow) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchOwnViewSeries", map[string]any{"show": string(show)})
}

func OpenPayeeProfileInvalidations(ctx context.Context, caller *Caller[Principal], payeeKey string) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchProfileEvents", map[string]any{"payeeKey": payeeKey})
}

func OpenOpenInvitesInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnInvites")
}

func OpenActiveApiKeysInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnApiKeys")
}

func OpenActiveOAuthGrantsInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnOAuthGrants")
}

func OpenEventRecordsInvalidations(ctx context.Context, caller *Caller[Principal], eventID golem.UUID) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchOwnEventRecords", map[string]any{"eventId": eventID})
}

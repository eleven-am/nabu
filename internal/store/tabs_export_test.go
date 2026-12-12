package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func OpenTabListInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnTabListTabMembers")
}

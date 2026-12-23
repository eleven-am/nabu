package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
	golemruntime "github.com/eleven-am/golem/go/runtime"
)

const (
	pageContinuationKeyID  = "feed-1"
	pageContinuationMaxAge = 24 * time.Hour
)

// NewPageConfig builds the paging configuration of the GraphQL engine. Page
// cursors are protected with the given key, expire after 24 hours and are scoped
// to the user they were issued to.
func NewPageConfig(continuationKey [32]byte) *golemruntime.PageConfig[Actor] {
	return &golemruntime.PageConfig[Actor]{
		ActiveKey: pageContinuationKeyID,
		Keys:      []golem.ContinuationKey{{ID: pageContinuationKeyID, Material: continuationKey}},
		MaxAge:    pageContinuationMaxAge,
		Scope:     pageAudienceOf,
	}
}

func pageAudienceOf(_ context.Context, actor Actor) (string, error) {
	return actor.UserID.String(), nil
}

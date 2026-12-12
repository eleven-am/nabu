package store

import "context"

func OpenApp[P any](ctx context.Context, config Config[P]) (*App[P], error) {
	config.EventDependencyEvidence = true
	return Open(ctx, config)
}

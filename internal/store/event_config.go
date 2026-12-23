package store

import "context"

// OpenApp opens the store application with the given configuration, switching on
// the engine's event dependency evidence first. It returns the error of Open.
func OpenApp[P any](ctx context.Context, config Config[P]) (*App[P], error) {
	config.EventDependencyEvidence = true
	return Open(ctx, config)
}

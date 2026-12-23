package httpapi

import (
	"context"
	"log/slog"

	"github.com/eleven-am/nabu/internal/store"
)

// principalKey is the context key under which the authenticated principal is stored.
type principalKey struct{}

// withPrincipal returns ctx carrying principal.
func withPrincipal(ctx context.Context, principal store.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// principalFromContext returns the principal stored in ctx, if any.
func principalFromContext(ctx context.Context) (store.Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(store.Principal)
	return principal, ok
}

// GraphQLConfig returns the GraphQL settings that tie the API to this package:
// the principal comes from the request context, WebSocket connections are tagged
// with the viewer's time zone, and internal errors are logged.
func GraphQLConfig(log *slog.Logger) store.GraphQLConfig[store.Principal] {
	return store.GraphQLConfig[store.Principal]{
		PrincipalFromContext: principalFromContext,
		WebSocketInit:        withLiveConnectionZone,
		ReportInternalError: func(ctx context.Context, err error) {
			log.ErrorContext(ctx, "graphql internal error", "error", err)
		},
	}
}

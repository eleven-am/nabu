package httpapi

import (
	"context"
	"log/slog"

	"github.com/eleven-am/nabu/internal/store"
)

type principalKey struct{}

func withPrincipal(ctx context.Context, principal store.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

func principalFromContext(ctx context.Context) (store.Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(store.Principal)
	return principal, ok
}

func GraphQLConfig(log *slog.Logger) store.GraphQLConfig[store.Principal] {
	return store.GraphQLConfig[store.Principal]{
		PrincipalFromContext: principalFromContext,
		WebSocketInit:        withLiveConnectionZone,
		ReportInternalError: func(ctx context.Context, err error) {
			log.ErrorContext(ctx, "graphql internal error", "error", err)
		},
	}
}

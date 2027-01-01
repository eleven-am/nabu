package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/eleven-am/nabu/internal/config"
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

// MCPApprover returns the authenticated browser principal eligible to approve a write.
func MCPApprover(ctx context.Context) (store.Principal, bool) {
	principal, ok := principalFromContext(ctx)
	return principal, ok && principal.Authenticated && principal.Scope == store.ScopeReadWrite &&
		(principal.Credential == store.CredentialJWT || principal.BrowserSession)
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

// mcpApprovalPage permits safe top-level navigation to the consent preview.
// POST approval keeps the normal explicit Origin requirement.
func (h *host) mcpApprovalPage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.deps.Auth.Mode != config.AuthProxy && r.Header.Get("Origin") == "" {
			r = r.Clone(r.Context())
			r.Header.Set("Origin", h.deps.Endpoints.Origin)
		}
		next.ServeHTTP(w, r)
	})
}

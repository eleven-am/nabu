package mcpapi

import (
	"context"
	"log/slog"
	"net/http"

	golemgraphql "github.com/eleven-am/golem/go/graphql"
	golemmcp "github.com/eleven-am/golem/go/mcp"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	declaredServerVersion = "1.0.0"
	writeKeyMetadataField = "nabu/write-key"
)

// NewDeclaredHandler serves the generated catalog after the host verifies the request.
// Writes are enabled only when the caller provides durable consent and receipt hooks.
func NewDeclaredHandler(app *store.App[store.Principal], log *slog.Logger, writes ...golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]) (http.Handler, error) {
	backend, err := app.MCP(golemgraphql.Config[store.Principal]{
		ReportInternalError: func(ctx context.Context, err error) {
			log.ErrorContext(ctx, "MCP execution failed", "error", err)
		},
	}, writes...)
	if err != nil {
		return nil, err
	}
	var writeKeys map[string]golemmcp.WriteKeySource
	if len(writes) != 0 {
		writeKeys = make(map[string]golemmcp.WriteKeySource)
		for _, name := range store.MCPWriteToolNames() {
			writeKeys[name] = golemmcp.WriteKeySource{Location: golemmcp.WriteKeyMetadata, Field: writeKeyMetadataField}
		}
	}
	handler, err := golemmcp.New(golemmcp.Config[store.Principal]{
		Backend:   backend,
		Name:      serverName,
		Version:   declaredServerVersion,
		WriteKeys: writeKeys,
		ResolvePrincipal: func(request *http.Request) (store.Principal, error) {
			principal, ok := principalOf(request)
			if !ok {
				return store.Principal{}, store.ErrCredentialRejected
			}
			return principal, nil
		},
		Eligible: func(ctx context.Context, principal store.Principal, tool golemmcp.Tool) bool {
			if principal.Scope != store.ScopeRead && principal.Scope != store.ScopeReadWrite {
				return false
			}
			if _, writes := writeKeys[tool.Name]; writes && principal.Scope != store.ScopeReadWrite {
				return false
			}
			if store.MCPToolRequiresAdmin(tool.Name) {
				actor, err := store.ResolveActor(ctx, app.System(), principal)
				return err == nil && actor.Role == store.RoleAdmin
			}
			return true
		},
	})
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		info := auth.TokenInfoFromContext(request.Context())
		if info != nil && !info.Expiration.IsZero() {
			ctx, cancel := context.WithDeadline(request.Context(), info.Expiration)
			defer cancel()
			request = request.WithContext(ctx)
		}
		handler.ServeHTTP(writer, request)
	}), nil
}

package mcpapi

import (
	"context"
	"log/slog"
	"net/http"

	golemgraphql "github.com/eleven-am/golem/go/graphql"
	golemmcp "github.com/eleven-am/golem/go/mcp"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/pdfdocs"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	serverName            = "nabu"
	declaredServerVersion = "1.0.0"
	writeKeyMetadataField = "nabu/write-key"
)

// NewDeclaredHandler serves the generated catalog after the host verifies the request.
// Writes are enabled only when the caller provides durable consent and receipt hooks.
func NewDeclaredHandler(app *store.App[store.Principal], log *slog.Logger, writes ...golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]) (http.Handler, error) {
	config, err := declaredConfig(app, log, writes...)
	if err != nil {
		return nil, err
	}
	return declaredTransport(config)
}

func declaredConfig(app *store.App[store.Principal], log *slog.Logger, writes ...golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]) (golemmcp.Config[store.Principal], error) {
	backend, err := app.MCP(golemgraphql.Config[store.Principal]{
		ReportInternalError: func(ctx context.Context, err error) {
			log.ErrorContext(ctx, "MCP execution failed", "error", err)
		},
	}, writes...)
	if err != nil {
		return golemmcp.Config[store.Principal]{}, err
	}
	var writeKeys map[string]golemmcp.WriteKeySource
	if len(writes) != 0 {
		writeKeys = make(map[string]golemmcp.WriteKeySource)
		for _, name := range store.MCPWriteToolNames() {
			writeKeys[name] = golemmcp.WriteKeySource{Location: golemmcp.WriteKeyMetadata, Field: writeKeyMetadataField}
		}
	}
	return golemmcp.Config[store.Principal]{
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
			_, writes := writeKeys[tool.Name]
			if (writes || tool.Name == "bank_connection_status") && principal.Scope != store.ScopeReadWrite {
				return false
			}
			if store.MCPToolRequiresAdmin(tool.Name) {
				actor, err := store.ResolveActor(ctx, app.System(), principal)
				return err == nil && actor.Role == store.RoleAdmin
			}
			return true
		},
	}, nil
}

func declaredTransport(config golemmcp.Config[store.Principal]) (http.Handler, error) {
	handler, err := golemmcp.New(config)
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
		ctx := store.WithMCPDocumentRenderer(request.Context(), store.MCPDocumentRenderer{Receipt: pdfdocs.Receipt, Tab: pdfdocs.Tab, AccountStatement: pdfdocs.AccountStatement, AllAccountsStatement: pdfdocs.AllAccountsStatement})
		handler.ServeHTTP(writer, request.WithContext(store.WithMCPReadLimits(ctx)))
	}), nil
}

func principalOf(request *http.Request) (store.Principal, bool) {
	return httpapi.PrincipalOfToken(auth.TokenInfoFromContext(request.Context()))
}

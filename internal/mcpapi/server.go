package mcpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	serverName = "nabu"
)

type toolSpec struct {
	name        string
	description string
	write       bool
}

type server struct {
	app       *store.App[store.Principal]
	principal store.Principal
	log       *slog.Logger
	tools     *mcp.Server
}

func NewHandler(app *store.App[store.Principal], log *slog.Logger) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(request *http.Request) *mcp.Server {
		principal, ok := principalOf(request)
		if !ok {
			return nil
		}
		return NewServer(app, principal, log)
	}, &mcp.StreamableHTTPOptions{Stateless: true})
}

func NewServer(app *store.App[store.Principal], principal store.Principal, log *slog.Logger) *mcp.Server {
	s := &server{
		app:       app,
		principal: principal,
		log:       log,
		tools:     mcp.NewServer(&mcp.Implementation{Name: serverName}, nil),
	}
	s.addAccountTools()
	s.addTransactionTools()
	s.addCategoryTools()
	s.addRecurringTools()
	s.addPayeeTools()
	s.addInsightTools()
	s.addSyncTools()
	s.addInviteTools()
	s.addDocumentTools()
	s.addTabTools()
	return s.tools
}

func principalOf(request *http.Request) (store.Principal, bool) {
	info := auth.TokenInfoFromContext(request.Context())
	if info == nil {
		return store.Principal{}, false
	}
	principal, ok := info.Extra[oauth.PrincipalExtraKey].(store.Principal)
	return principal, ok && principal.Authenticated
}

type operation[In, Out any] func(ctx context.Context, caller *store.Caller[store.Principal], input In) (Out, error)

func register[In, Out any](s *server, spec toolSpec, run operation[In, Out]) {
	addTool(s, spec, func(ctx context.Context, caller *store.Caller[store.Principal], input In) (*mcp.CallToolResult, Out, error) {
		output, err := run(ctx, caller, input)
		return nil, output, err
	})
}

type toolRun[In, Out any] func(ctx context.Context, caller *store.Caller[store.Principal], input In) (*mcp.CallToolResult, Out, error)

func addTool[In, Out any](s *server, spec toolSpec, run toolRun[In, Out]) {
	tool := &mcp.Tool{Name: spec.name, Description: spec.description}
	if !spec.write {
		tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
	}
	mcp.AddTool(s.tools, tool, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		var none Out
		caller, err := s.app.ForPrincipal(ctx, s.principal)
		if err != nil {
			return nil, none, s.failure(spec, err)
		}
		result, output, err := run(ctx, caller, input)
		if err != nil {
			return nil, none, s.failure(spec, err)
		}
		return result, output, nil
	})
}

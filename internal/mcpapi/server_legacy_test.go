package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/store"
)

// toolSpec names an MCP tool, describes it to the client, and states whether it
// changes data. Tools with write false are annotated read-only.
type toolSpec struct {
	name        string
	description string
	write       bool
}

// server is the tool server of one principal: it holds the store application, the
// principal every tool call acts for, and the underlying MCP server tools are added to.
type server struct {
	app       *store.App[store.Principal]
	principal store.Principal
	log       *slog.Logger
	tools     *mcp.Server
}

// NewServer builds the MCP server for one principal with every nabu tool
// registered. Tool calls act through app as that principal.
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

// operation is the body of a tool: it receives the principal-bound caller and the
// decoded input and returns the structured output or an error.
type operation[In, Out any] func(ctx context.Context, caller *store.Caller[store.Principal], input In) (Out, error)

// register adds a tool whose body is an operation, producing structured output
// only (no custom content result).
func register[In, Out any](s *server, spec toolSpec, run operation[In, Out]) {
	addTool(s, spec, func(ctx context.Context, caller *store.Caller[store.Principal], input In) (*mcp.CallToolResult, Out, error) {
		output, err := run(ctx, caller, input)
		return nil, output, err
	})
}

// toolRun is the lower-level body of a tool; unlike operation it may also return
// a custom CallToolResult.
type toolRun[In, Out any] func(ctx context.Context, caller *store.Caller[store.Principal], input In) (*mcp.CallToolResult, Out, error)

// addTool adds a tool to the MCP server. Each call first binds a store caller to
// the server's principal, then runs the tool, and converts any error into the
// client-facing failure message (see failure). Tools not marked write are
// annotated read-only.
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

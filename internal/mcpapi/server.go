// Package mcpapi serves nabu's Model Context Protocol endpoint: a set of tools
// through which an MCP client reads and manages the finances of the signed-in user.
//
// NewHandler returns the streamable-HTTP handler. It is stateless: every request
// builds a fresh tool server for the principal that the verified credential on the
// request identifies (an OAuth token in built-in mode, the proxy's assertion in
// proxy mode, the identity provider's access token in OIDC mode), and refuses requests
// that carry no principal. Each tool runs through
// the store with a caller bound to that principal, so the store's own access rules
// apply to every call.
//
// Tools are grouped by file: accounts and bank connections, transactions,
// categories, recurring charges, payees, insights, bank sync, invites, documents
// and tabs. A tool not marked write is annotated read-only for the client. The
// package does not check scope itself: the store refuses a write by a credential
// of read scope, and the package only turns that refusal into a clear message.
//
// Failures reach the client as plain messages: validation, not-found, conflict and
// limit errors keep their meaning with field names rewritten to the tool's
// snake_case input names, and anything unexpected is logged and reported only as
// an internal error.
package mcpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	serverName = "nabu"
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

// NewHandler returns the http.Handler of the MCP endpoint. It is stateless and
// builds a tool server per request for the principal carried by the request's
// verified token (see the package comment for what that is in each mode); a request
// without a usable principal gets no server and is
// refused. It does not verify the token itself: the bearer-token middleware in
// front of it must have done so.
func NewHandler(app *store.App[store.Principal], log *slog.Logger) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(request *http.Request) *mcp.Server {
		principal, ok := principalOf(request)
		if !ok {
			return nil
		}
		return NewServer(app, principal, log)
	}, &mcp.StreamableHTTPOptions{Stateless: true})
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

// principalOf extracts the store principal from the verified token attached to the
// request context; ok is false when the token carries none.
func principalOf(request *http.Request) (store.Principal, bool) {
	return httpapi.PrincipalOfToken(auth.TokenInfoFromContext(request.Context()))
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

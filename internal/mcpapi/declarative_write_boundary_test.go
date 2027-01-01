package mcpapi_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	golemgraphql "github.com/eleven-am/golem/go/graphql"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredCategoryWriteCommitsWithReceiptAndRollsBackOnReceiptFailure(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	principal := apiKeyPrincipal(t, env, alice, store.ScopeReadWrite)
	failRecord := true
	recordCalls := 0
	backend, err := env.App.MCP(golemgraphql.Config[store.Principal]{
		ReportInternalError: func(ctx context.Context, err error) {
			slog.ErrorContext(ctx, "MCP write fixture failed", "error", err)
		},
	}, golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]{
		Claim: func(_ context.Context, caller store.Principal, _ *store.CallerTx[store.Principal], attempt golemgraphql.MCPWriteAttempt) (golemgraphql.MCPWriteClaim, error) {
			if caller.UserID != alice.ID || attempt.Tool != "create_category" || attempt.IdempotencyKey != "fixture-write" {
				return golemgraphql.MCPWriteClaim{State: golemgraphql.MCPWriteDenied}, nil
			}
			return golemgraphql.MCPWriteClaim{Execute: true, Receipt: "fixture-receipt"}, nil
		},
		Record: func(_ context.Context, _ store.Principal, _ *store.CallerTx[store.Principal], _ golemgraphql.MCPWriteAttempt, receipt string) error {
			require.Equal(t, "fixture-receipt", receipt)
			recordCalls++
			if failRecord {
				return errors.New("fixture receipt failure")
			}
			return nil
		},
	})
	require.NoError(t, err)
	args := map[string]any{"name": "Fixture category", "color": "ash"}
	result := backend.ExecuteMCPWrite(t.Context(), principal, "create_category", "fixture-write", args)
	require.Equal(t, golemgraphql.MCPWriteDenied, result.State, "%+v", result.Response.Errors)
	require.Equal(t, 1, recordCalls)
	rows, err := env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.Zero(t, rows)

	failRecord = false
	result = backend.ExecuteMCPWrite(t.Context(), principal, "create_category", "fixture-write", args)
	require.Equal(t, golemgraphql.MCPWriteCommitted, result.State, "%+v", result.Response.Errors)
	require.Equal(t, "fixture-receipt", result.Receipt)
	rows, err = env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.EqualValues(t, 1, rows)
}

func TestDeclaredCategoryWriteRequiresWriteScopeAndSerializesConcurrentCalls(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	var records atomic.Int32
	handler, err := mcpapi.NewDeclaredHandler(env.App, slog.Default(), golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]{
		Claim: func(_ context.Context, principal store.Principal, _ *store.CallerTx[store.Principal], attempt golemgraphql.MCPWriteAttempt) (golemgraphql.MCPWriteClaim, error) {
			if principal.UserID != alice.ID || attempt.Tool != "create_category" {
				return golemgraphql.MCPWriteClaim{State: golemgraphql.MCPWriteDenied}, nil
			}
			return golemgraphql.MCPWriteClaim{Execute: true, Receipt: attempt.IdempotencyKey}, nil
		},
		Record: func(context.Context, store.Principal, *store.CallerTx[store.Principal], golemgraphql.MCPWriteAttempt, string) error {
			records.Add(1)
			return nil
		},
	})
	require.NoError(t, err)
	reader := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, alice, store.ScopeRead))
	writer := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	requireCategoryToolVisibility(t, reader, false)
	requireCategoryToolVisibility(t, writer, true)
	_, err = reader.session.CallTool(t.Context(), categoryWriteParams("read-token", "Hidden"))
	require.ErrorContains(t, err, "unknown tool")
	require.Zero(t, records.Load())

	type outcome struct {
		result *mcp.CallToolResult
		err    error
	}
	ready := make(chan struct{})
	finished := make(chan outcome, 2)
	for _, name := range []string{"Fixture dining", "Fixture shopping"} {
		go func() {
			<-ready
			result, err := writer.session.CallTool(t.Context(), categoryWriteParams("write-"+strings.ReplaceAll(name, " ", "-"), name))
			finished <- outcome{result, err}
		}()
	}
	close(ready)
	for range 2 {
		completed := <-finished
		require.NoError(t, completed.err)
		require.False(t, completed.result.IsError, "%+v", completed.result.Content)
	}
	count, err := env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	require.EqualValues(t, 2, records.Load())
}

func requireCategoryToolVisibility(t *testing.T, client *client, visible bool) {
	t.Helper()
	tools, err := client.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Equal(t, visible, slices.ContainsFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "create_category" }))
}

func categoryWriteParams(key, name string) *mcp.CallToolParams {
	return &mcp.CallToolParams{
		Name:      "create_category",
		Arguments: map[string]any{"name": name, "color": "ash", store.MCPRequestID: key},
	}
}

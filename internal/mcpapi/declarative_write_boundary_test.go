package mcpapi_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	golemgraphql "github.com/eleven-am/golem/go/graphql"
	"github.com/stretchr/testify/require"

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
			if caller.UserID != alice.ID || attempt.Tool != "create_category" || attempt.IdempotencyKey != "fixture-consent" {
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
	result := backend.ExecuteMCPWrite(t.Context(), principal, "create_category", "fixture-consent", args)
	require.Equal(t, golemgraphql.MCPWriteDenied, result.State, "%+v", result.Response.Errors)
	require.Equal(t, 1, recordCalls)
	rows, err := env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.Zero(t, rows)

	failRecord = false
	result = backend.ExecuteMCPWrite(t.Context(), principal, "create_category", "fixture-consent", args)
	require.Equal(t, golemgraphql.MCPWriteCommitted, result.State, "%+v", result.Response.Errors)
	require.Equal(t, "fixture-receipt", result.Receipt)
	rows, err = env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.EqualValues(t, 1, rows)
}

package mcpapi_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	golemgraphql "github.com/eleven-am/golem/go/graphql"
	"github.com/eleven-am/golem/go/queue"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const payeeFixtureReceipt = "fixture-link"

func TestDeclaredLinkPayeeCommitsRevisionAndRegroupsAfterReceipt(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := seedLedger(t, env, alice, "Checking")
	ledger.post(t, env, booking{external: "source", date: "2026-11-01", amount: "9.00", direction: store.DirectionDebit, merchant: "Fixture Source"})
	ledger.post(t, env, booking{external: "target", date: "2026-11-02", amount: "10.00", direction: store.DirectionDebit, merchant: "Fixture Target"})
	principal := apiKeyPrincipal(t, env, alice, store.ScopeReadWrite)
	failReceipt := true
	backend, err := env.App.MCP(golemgraphql.Config[store.Principal]{
		ReportInternalError: func(ctx context.Context, err error) {
			slog.ErrorContext(ctx, "MCP payee fixture failed", "error", err)
		},
	}, golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]{
		Claim: func(context.Context, store.Principal, *store.CallerTx[store.Principal], golemgraphql.MCPWriteAttempt) (golemgraphql.MCPWriteClaim, error) {
			return golemgraphql.MCPWriteClaim{Execute: true, Receipt: payeeFixtureReceipt}, nil
		},
		Record: func(ctx context.Context, principal store.Principal, tx *store.CallerTx[store.Principal], _ golemgraphql.MCPWriteAttempt, receipt string) error {
			_, err := store.SystemEscape(tx).Tabs.Create(ctx, store.Tabs.Create(
				store.Tabs.UserID.Create(principal.UserID), store.Tabs.Name.Create(receipt),
			))
			if err != nil {
				return err
			}
			if failReceipt {
				return errors.New("fixture receipt failure")
			}
			return nil
		},
	})
	require.NoError(t, err)
	args := map[string]any{"payee": "Fixture Source", "same_as": "Fixture Target"}
	failed := backend.ExecuteMCPWrite(t.Context(), principal, "link_payee", payeeFixtureReceipt, args)
	require.Equal(t, golemgraphql.MCPWriteDenied, failed.State)
	require.Equal(t, int64(0), fixtureLedgerRevision(t, env, alice))
	require.Empty(t, payeeRegroupJobs(t, env))
	requirePayeeFixtureRows(t, env, alice, 0)

	failReceipt = false
	readOnly := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	denied := backend.ExecuteMCPWrite(t.Context(), readOnly, "link_payee", payeeFixtureReceipt, args)
	require.Equal(t, golemgraphql.MCPWriteDenied, denied.State)
	require.Zero(t, fixtureLedgerRevision(t, env, alice))
	require.Empty(t, payeeRegroupJobs(t, env))
	requirePayeeFixtureRows(t, env, alice, 0)

	committed := backend.ExecuteMCPWrite(t.Context(), principal, "link_payee", payeeFixtureReceipt, args)
	require.Equal(t, golemgraphql.MCPWriteCommitted, committed.State, "%+v", committed.Response.Errors)
	require.Equal(t, payeeFixtureReceipt, committed.Receipt)
	require.Equal(t, map[string]any{"linked": true}, committed.Response.Data)
	revision := fixtureLedgerRevision(t, env, alice)
	require.Equal(t, int64(1), revision)
	jobs := payeeRegroupJobs(t, env)
	require.Len(t, jobs, 1)
	requirePayeeFixtureRows(t, env, alice, 1)
	require.Equal(t, queue.StatePending, jobs[0].State)
	waitForPayeeRegroup(t, env, jobs[0].ID)
	c := connectDeclaredMCP(t, env, principal)
	listed := listNovember(t, c, map[string]any{"payee": "Fixture Target"})
	require.Len(t, listed, 2)
}

func requirePayeeFixtureRows(t *testing.T, env *storetest.Env, user storetest.TestUser, want int64) {
	t.Helper()
	aliases, err := env.System.PayeeRules.Count(t.Context(),
		store.PayeeRules.Where(store.PayeeRules.UserID.Eq(user.ID).And(store.PayeeRules.SameAsSource.Eq(store.AliasUser))))
	require.NoError(t, err)
	require.Equal(t, want, aliases, "caller-owned aliases")
	receipts, err := env.System.Tabs.Count(t.Context(),
		store.Tabs.Where(store.Tabs.UserID.Eq(user.ID).And(store.Tabs.Name.Eq(payeeFixtureReceipt))))
	require.NoError(t, err)
	require.Equal(t, want, receipts, "durable fixture receipt markers")
}

func payeeRegroupJobs(t *testing.T, env *storetest.Env) []queue.Status {
	t.Helper()
	pending, err := env.Deps.RegroupJob.New(store.RegroupPayload{})
	require.NoError(t, err)
	page, err := env.App.QueueOperator().List(t.Context(), queue.JobQuery{Types: []string{pending.TypeName()}, Limit: 2})
	require.NoError(t, err)
	return page.Jobs
}

func waitForPayeeRegroup(t *testing.T, env *storetest.Env, id queue.JobID) {
	t.Helper()
	const (
		deadline = 10 * time.Second
		poll     = 20 * time.Millisecond
	)
	env.StartWorker(t)
	require.EventuallyWithT(t, func(check *assert.CollectT) {
		status, err := env.App.QueueOperator().Inspect(t.Context(), id)
		require.NoError(check, err)
		require.Equal(check, queue.StateSucceeded, status.State)
	}, deadline, poll)
}

func fixtureLedgerRevision(t *testing.T, env *storetest.Env, user storetest.TestUser) int64 {
	t.Helper()
	row, found, err := env.System.LedgerRevisions.FindFirst(t.Context(), store.LedgerRevisions.Where(store.LedgerRevisions.ID.Eq(user.ID)), store.LedgerRevisions.Select(store.LedgerRevisions.Revision))
	require.NoError(t, err)
	if !found {
		return 0
	}
	revision, ok := golem.Value(row, store.LedgerRevisions.Revision).Get()
	require.True(t, ok)
	return revision
}

package mcpapi_test

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	golemgraphql "github.com/eleven-am/golem/go/graphql"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredLocalWriteToolsKeepOwnerAndAdminRules(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	bob := env.AddUser(t, "bob", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	category, err := store.Mutate(t.Context(), caller, store.CreateCategory, store.CreateCategoryArgs{Name: "Starting name", Color: store.ColorAsh})
	require.NoError(t, err)
	categoryID, ok := golem.Value(category, store.Categories.ID).Get()
	require.True(t, ok)
	invite, err := store.Mutate(t.Context(), caller, store.CreateInvite, store.CreateInviteArgs{Email: "invite-fixture@example.test"})
	require.NoError(t, err)
	inviteID, ok := golem.Value(invite.Invite, store.Invites.ID).Get()
	require.True(t, ok)

	handler := newFixtureWriteHandler(t, env)
	admin := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	member := connectDeclaredHandler(t, handler, apiKeyPrincipal(t, env, bob, store.ScopeReadWrite))

	update := map[string]any{"id": categoryID.String(), "name": "Replacement name"}
	outcome, err := callDeclaredWrite(t, member, "update_category", "other-user", update)
	require.NoError(t, err)
	require.True(t, outcome.IsError)
	requireCommittedWrite(t, admin, "update_category", "owner-update", update)
	changed, err := caller.Categories.FindUnique(t.Context(), store.Categories.ByID.Value(categoryID), store.Categories.Select(store.Categories.Name, store.Categories.Color))
	require.NoError(t, err)
	name, ok := golem.Value(changed, store.Categories.Name).Get()
	require.True(t, ok)
	require.Equal(t, "Replacement name", name)
	color, ok := golem.Value(changed, store.Categories.Color).Get()
	require.True(t, ok)
	require.Equal(t, store.ColorAsh, color)

	revoke := map[string]any{"id": inviteID.String()}
	_, err = callDeclaredWrite(t, member, "revoke_invite", "member-revoke", revoke)
	require.ErrorContains(t, err, "unknown tool")
	requireCommittedWrite(t, admin, "revoke_invite", "admin-revoke", revoke)
	revoked, err := caller.Invites.FindUnique(t.Context(), store.Invites.ByID.Value(inviteID), store.Invites.Select(store.Invites.RevokedAt))
	require.NoError(t, err)
	require.True(t, golem.Value(revoked, store.Invites.RevokedAt).IsPresent())

	requireCommittedWrite(t, member, "create_tab", "member-tab", map[string]any{"name": "  Fixture trip  "})
	tabs, _, err := store.NewestTabs(t.Context(), env.Caller(t, bob, store.ScopeRead), 2)
	require.NoError(t, err)
	require.Len(t, tabs, 1)
	require.Equal(t, "Fixture trip", tabs[0].Name)
}

func callDeclaredWrite(t *testing.T, client *client, name, key string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	input := maps.Clone(args)
	input[store.MCPRequestID] = key
	return client.session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: name, Arguments: input,
	})
}

func requireCommittedWrite(t *testing.T, client *client, name, key string, args map[string]any) {
	t.Helper()
	result, err := callDeclaredWrite(t, client, name, key, args)
	require.NoError(t, err)
	require.False(t, result.IsError, "%+v", result.Content)
}

func newFixtureWriteHandler(t *testing.T, env *storetest.Env) http.Handler {
	t.Helper()
	handler, err := mcpapi.NewDeclaredHandler(env.App, slog.Default(), golemgraphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]{
		Claim: func(_ context.Context, _ store.Principal, _ *store.CallerTx[store.Principal], attempt golemgraphql.MCPWriteAttempt) (golemgraphql.MCPWriteClaim, error) {
			return golemgraphql.MCPWriteClaim{Execute: true, Receipt: attempt.IdempotencyKey}, nil
		},
		Record: func(context.Context, store.Principal, *store.CallerTx[store.Principal], golemgraphql.MCPWriteAttempt, string) error {
			return nil
		},
	})
	require.NoError(t, err)
	return handler
}

func TestDeclaredMCPRemainingLocalWrites(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	account := seedLedger(t, env, alice, "Checking")
	account.post(t, env, booking{external: "fixture", date: "2026-11-03", amount: "12.00", direction: store.DirectionDebit, merchant: "Fixture Shop"})
	reader := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, alice, store.ScopeRead))
	event := listNovember(t, reader, nil)[0].EventID
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	category, err := store.Mutate(t.Context(), caller, store.CreateCategory, store.CreateCategoryArgs{Name: "Fixture category", Color: store.ColorAsh})
	require.NoError(t, err)
	categoryID, ok := golem.Value(category, store.Categories.ID).Get()
	require.True(t, ok)
	tab, err := store.Mutate(t.Context(), caller, store.CreateTab, store.CreateTabArgs{Name: "Fixture tab"})
	require.NoError(t, err)

	c := connectDeclaredHandler(t, newFixtureWriteHandler(t, env), apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	requireCommittedWrite(t, c, "assign_category", "assign", map[string]any{"payee": "Fixture Shop", "category_id": categoryID.String()})
	assigned := listNovember(t, reader, nil)
	require.NotNil(t, assigned[0].Category)
	require.Equal(t, "Fixture category", assigned[0].Category.Name)
	requireCommittedWrite(t, c, "reset_category", "reset", map[string]any{"event_id": event})
	requireCommittedWrite(t, c, "delete_category", "delete", map[string]any{"id": categoryID.String()})
	membership := map[string]any{"tab_id": tab.ID.String(), "event_ids": []string{event}}
	requireCommittedWrite(t, c, "add_to_tab", "add", membership)
	view, err := store.ViewTab(t.Context(), caller, store.TabArgs{ID: tab.ID})
	require.NoError(t, err)
	require.EqualValues(t, 1, view.Count)
	requireCommittedWrite(t, c, "remove_from_tab", "remove", membership)
	view, err = store.ViewTab(t.Context(), caller, store.TabArgs{ID: tab.ID})
	require.NoError(t, err)
	require.Zero(t, view.Count)
}

package mcpapi_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredHandlerRequiresVerifiedTokenInfo(t *testing.T) {
	env := storetest.New(t)
	handler, err := mcpapi.NewCutoverHandler(env.App, env.Deps, slog.Default())
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer unverified")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	require.Equal(t, http.StatusUnauthorized, response.Code)
}

func TestDeclaredSyncStatusReturnsOnlyCallerData(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	for _, user := range []storetest.TestUser{alice, bob} {
		for _, suffix := range []string{"-one", "-two"} {
			_, err := env.System.SyncRuns.Create(t.Context(), store.SyncRuns.Create(
				store.SyncRuns.UserID.Create(user.ID),
				store.SyncRuns.JobID.Create(user.Username+suffix),
				store.SyncRuns.Trigger.Create(store.TriggerManual),
			))
			require.NoError(t, err)
		}
	}
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	declared := connectDeclaredMCP(t, env, principal)
	args := map[string]any{"limit": 1}
	var got struct {
		Runs []struct {
			ID      string
			Status  string
			Trigger string
		}
	}
	declared.succeed(t, "sync_status", args, &got)
	require.Len(t, got.Runs, 1)
	require.Equal(t, "manual", got.Runs[0].Trigger)
	id, err := golem.ParseUUID(got.Runs[0].ID)
	require.NoError(t, err)
	row, err := env.Caller(t, alice, store.ScopeRead).SyncRuns.FindUnique(t.Context(), store.SyncRuns.ByID.Value(id), store.SyncRuns.Select(store.SyncRuns.ID))
	require.NoError(t, err)
	require.NotNil(t, row)
	require.True(t, declared.call(t, "sync_status", map[string]any{"limit": 21}).failed)
}

func TestDeclaredListBanksReturnsOnlyCallerData(t *testing.T) {
	env := storetest.New(t)
	env.ConfigureBanking(t)
	env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Fixture bank", Country: "FR"})
	member := env.AddUser(t, "member", store.RoleMember)
	principal := apiKeyPrincipal(t, env, member, store.ScopeRead)
	declared := connectDeclaredMCP(t, env, principal)
	tools, err := declared.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	index := slices.IndexFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "list_banks" })
	require.NotEqual(t, -1, index)
	require.NotNil(t, tools.Tools[index].Annotations)
	require.NotNil(t, tools.Tools[index].Annotations.OpenWorldHint)
	require.True(t, *tools.Tools[index].Annotations.OpenWorldHint)
	var got struct {
		Banks []struct{ Name, Country string }
	}
	args := map[string]any{"country": "FR"}
	declared.succeed(t, "list_banks", args, &got)
	require.Len(t, got.Banks, 1)
	require.Equal(t, "Fixture bank", got.Banks[0].Name)
	require.Equal(t, "FR", got.Banks[0].Country)
}

func TestDeclaredListInvitesRequiresAdminAndReturnsOwnedInvites(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "admin", store.RoleAdmin)
	other := env.AddUser(t, "other-admin", store.RoleAdmin)
	for _, user := range []storetest.TestUser{admin, other} {
		_, err := store.Mutate(t.Context(), env.Caller(t, user, store.ScopeReadWrite), store.CreateInvite,
			store.CreateInviteArgs{Email: user.Username + "-invite@example.test"})
		require.NoError(t, err)
	}
	member := env.AddUser(t, "member", store.RoleMember)
	memberClient := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, member, store.ScopeReadWrite))
	tools, err := memberClient.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "list_invites" }))
	_, err = memberClient.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_invites", Arguments: map[string]any{}})
	require.ErrorContains(t, err, "unknown tool")

	adminClient := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, admin, store.ScopeRead))
	var got struct {
		Invites []struct {
			ID    string
			Email string
		}
	}
	adminClient.succeed(t, "list_invites", map[string]any{}, &got)
	require.Len(t, got.Invites, 1)
	require.Equal(t, "admin-invite@example.test", got.Invites[0].Email)
}

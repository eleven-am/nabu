package mcpapi_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	golemgraphql "github.com/eleven-am/golem/go/graphql"
	golemmcp "github.com/eleven-am/golem/go/mcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredListCategoriesMatchesLegacyTool(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedCategories(t, env, alice)
	writer := connect(t, env, alice, store.ScopeReadWrite)
	writer.succeed(t, "create_category", map[string]any{"name": "Pets", "color": "ash"}, &struct{}{})

	for _, user := range []storetest.TestUser{alice, bob} {
		t.Run(user.Username, func(t *testing.T) {
			principal := apiKeyPrincipal(t, env, user, store.ScopeRead)
			legacy := connectPrincipal(t, env, principal)
			declared := connectDeclaredMCP(t, env, principal)
			tools, err := declared.session.ListTools(t.Context(), nil)
			require.NoError(t, err)
			index := slices.IndexFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "list_categories" })
			require.NotEqual(t, -1, index)
			tool := tools.Tools[index]
			require.Equal(t, "List categories", tool.Title)
			require.NotEmpty(t, tool.Description)
			require.NotNil(t, tool.Annotations)
			require.True(t, tool.Annotations.ReadOnlyHint)
			require.True(t, tool.Annotations.IdempotentHint)
			require.NotNil(t, tool.Annotations.DestructiveHint)
			require.False(t, *tool.Annotations.DestructiveHint)
			require.NotNil(t, tool.Annotations.OpenWorldHint)
			require.False(t, *tool.Annotations.OpenWorldHint)

			var want categoryList
			legacy.succeed(t, tool.Name, nil, &want)
			var got categoryPageResult
			declared.succeed(t, tool.Name, map[string]any{}, &got)
			require.Equal(t, want, got.Page.categoryList)
			require.Nil(t, got.Page.Next)
		})
	}
}

type categoryPageResult struct {
	Page struct {
		categoryList
		Next *string `json:"next_cursor"`
	} `json:"category_page"`
}

func TestDeclaredListCategoriesContinuesPastTheCategoryLimit(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	// Seed directly to cover data beyond the limit enforced by CreateCategory.
	err := env.System.Transaction(t.Context(), func(tx *store.SystemTx[store.Principal]) error {
		for i := range store.MaxCategories + 1 {
			_, err := tx.Categories.Create(t.Context(), store.Categories.Create(
				store.Categories.UserID.Create(alice.ID),
				store.Categories.Name.Create(fmt.Sprintf("Fixture category %03d", i)),
				store.Categories.Color.Create(store.ColorAsh),
			), store.Categories.Select(store.Categories.ID))
			if err != nil {
				return err
			}
		}
		return nil
	})
	require.NoError(t, err)
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	declared := connectDeclaredMCP(t, env, principal)
	legacy := connectPrincipal(t, env, principal)
	var want categoryList
	legacy.succeed(t, "list_categories", nil, &want)
	require.Len(t, want.Categories, store.MaxCategories+1)

	var first, last categoryPageResult
	declared.succeed(t, "list_categories", map[string]any{}, &first)
	require.Len(t, first.Page.Categories, store.MaxCategories)
	require.NotNil(t, first.Page.Next)
	declared.succeed(t, "list_categories", map[string]any{"cursor": *first.Page.Next}, &last)
	require.Nil(t, last.Page.Next)
	require.Equal(t, want.Categories, append(first.Page.Categories, last.Page.Categories...))
}

func TestDeclaredMCPHidesReadToolsWithoutReadScope(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	principal.Scope = ""
	client := connectDeclaredMCP(t, env, principal)
	tools, err := client.session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Empty(t, tools.Tools)
	_, err = client.session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "list_categories", Arguments: map[string]any{},
	})
	require.ErrorContains(t, err, "unknown tool")
}

func connectDeclaredMCP(t *testing.T, env *storetest.Env, principal store.Principal) *client {
	t.Helper()
	backend, err := env.App.MCP(golemgraphql.Config[store.Principal]{
		ReportInternalError: func(ctx context.Context, err error) {
			slog.ErrorContext(ctx, "MCP pilot execution failed", "error", err)
		},
	})
	require.NoError(t, err)
	handler, err := golemmcp.New(golemmcp.Config[store.Principal]{
		Backend: backend, Name: "nabu", Version: "test",
		ResolvePrincipal: func(*http.Request) (store.Principal, error) { return principal, nil },
		Eligible: func(_ context.Context, principal store.Principal, _ golemmcp.Tool) bool {
			return principal.Authenticated && (principal.Scope == store.ScopeRead || principal.Scope == store.ScopeReadWrite)
		},
	})
	require.NoError(t, err)
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := mcpClient.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return &client{session: session}
}

package mcpapi_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDeclaredListCategoriesExposesOrderedCallerCategories(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedCategories(t, env, alice)
	seedCategories(t, env, bob)
	_, err := store.Mutate(t.Context(), env.Caller(t, alice, store.ScopeReadWrite), store.CreateCategory, store.CreateCategoryArgs{Name: "Pets", Color: store.ColorAsh})
	require.NoError(t, err)

	for _, user := range []storetest.TestUser{alice, bob} {
		t.Run(user.Username, func(t *testing.T) {
			principal := apiKeyPrincipal(t, env, user, store.ScopeRead)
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

			var got categoryPageResult
			declared.succeed(t, tool.Name, map[string]any{}, &got)
			require.NotEmpty(t, got.Page.Categories)
			matches := slices.ContainsFunc(got.Page.Categories, func(category categoryFixtureView) bool { return category.Name == "Pets" && category.BuiltinKey == "" })
			require.Equal(t, user.ID == alice.ID, matches)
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
	var first, last categoryPageResult
	declared.succeed(t, "list_categories", map[string]any{}, &first)
	require.Len(t, first.Page.Categories, store.MaxCategories)
	require.NotNil(t, first.Page.Next)
	declared.succeed(t, "list_categories", map[string]any{"cursor": *first.Page.Next}, &last)
	require.Nil(t, last.Page.Next)
	all := append(first.Page.Categories, last.Page.Categories...)
	require.Len(t, all, store.MaxCategories+1)
	require.True(t, slices.IsSortedFunc(all, func(a, b categoryFixtureView) int { return strings.Compare(a.Name, b.Name) }))
	require.False(t, slices.ContainsFunc(all, func(category categoryFixtureView) bool { return category.Name == "Other user's category" }))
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
	handler, err := mcpapi.NewCutoverHandler(env.App, env.Deps, slog.Default())
	require.NoError(t, err)
	return connectDeclaredHandler(t, handler, principal)
}

func connectDeclaredHandler(t *testing.T, handler http.Handler, principal store.Principal) *client {
	t.Helper()
	verified := auth.RequireBearerToken(func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		return httpapi.TokenInfoFor(principal, time.Now().Add(time.Minute)), nil
	}, nil)(handler)
	host := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		request.Header.Set("Authorization", "Bearer fixture")
		verified.ServeHTTP(writer, request)
	}))
	t.Cleanup(host.Close)
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := mcpClient.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return &client{session: session}
}

func seedCategories(t *testing.T, env *storetest.Env, user storetest.TestUser) {
	t.Helper()
	err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.EnsureBuiltinCategories(context.Background(), tx, user.ID)
	})
	if err != nil {
		t.Fatalf("seed categories for %s: %v", user.Username, err)
	}
}

type categoryFixtureView struct {
	ID         string
	Name       string
	Color      string
	BuiltinKey string `json:"builtin_key"`
}
type categoryList struct{ Categories []categoryFixtureView }

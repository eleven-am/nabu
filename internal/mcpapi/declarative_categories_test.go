package mcpapi_test

import (
	"context"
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
			declared, _ := connectDeclaredMCP(t, env, principal)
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

			var want, got categoryList
			legacy.succeed(t, tool.Name, nil, &want)
			declared.succeed(t, tool.Name, map[string]any{}, &got)
			require.Equal(t, want, got)
		})
	}
}

func connectDeclaredMCP(t *testing.T, env *storetest.Env, principal store.Principal) (*client, *golemgraphql.MCPRuntime[store.Principal]) {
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
			return principal.Authenticated
		},
	})
	require.NoError(t, err)
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := mcpClient.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return &client{session: session}, backend
}

package mcpapi_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestMCPCutoverRequiresExplicitConsentAndReplaysReceipt(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "alice", store.RoleMember)
	other := env.AddUser(t, "bob", store.RoleMember)
	log := slog.Default()
	handler, approval, err := mcpapi.NewCutoverHandlers(env.App, env.Deps, log)
	require.NoError(t, err)
	host := httptest.NewServer(httpapi.New(httpapi.Config{
		Logger: log, App: env.App, System: env.System, Deps: env.Deps,
		GraphQL: http.NotFoundHandler(), MCP: handler, MCPApproval: approval,
		MCPVerifier: oauth.NewVerifier(env.System, env.Deps, log),
	}))
	t.Cleanup(host.Close)
	key, err := store.Mutate(t.Context(), env.Caller(t, owner, store.ScopeReadWrite), store.CreateApiKey, store.CreateApiKeyArgs{
		Name: "cutover fixture", Scope: golem.InputValueOf(store.ScopeReadWrite),
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, config.MCPPath+"?action=prepare",
		strings.NewReader(`{"tool":"create_category","arguments":{"name":"Fixture category","color":"ash"}}`))
	req.Header.Set("Authorization", "Bearer "+key.Key)
	response := httptest.NewRecorder()
	host.Config.Handler.ServeHTTP(response, req)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var proposal struct {
		Receipt  string `json:"receipt"`
		WriteKey string `json:"write_key"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &proposal))
	require.NotEmpty(t, proposal.WriteKey)

	session, err := mcp.NewClient(&mcp.Implementation{Name: "cutover-fixture"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: host.URL + config.MCPPath, HTTPClient: &http.Client{Transport: mountedMCPBearer(key.Key)}, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	call := func(name string) *mcp.CallToolResult {
		result, err := session.CallTool(t.Context(), categoryWriteParams(proposal.WriteKey, name))
		require.NoError(t, err)
		return result
	}
	require.True(t, call("Fixture category").IsError)

	path := httpapi.MCPApprovalPath + proposal.Receipt
	browser := func(method string, user storetest.TestUser, origin string) *httptest.ResponseRecorder {
		token, err := store.Login(t.Context(), env.System, store.LoginArgs{Username: user.Username, Password: storetest.Password})
		require.NoError(t, err)
		request := httptest.NewRequest(method, path, nil)
		request.AddCookie(&http.Cookie{Name: env.Deps.Endpoints.SessionCookie.Name, Value: token.Token})
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		host.Config.Handler.ServeHTTP(recorder, request)
		return recorder
	}
	require.Equal(t, http.StatusNotFound, browser(http.MethodGet, other, "").Code)
	preview := browser(http.MethodGet, owner, "")
	require.Equal(t, http.StatusOK, preview.Code)
	require.Contains(t, preview.Body.String(), "Fixture category")
	require.Equal(t, http.StatusForbidden, browser(http.MethodPost, owner, "https://foreign.test").Code)
	require.Equal(t, http.StatusOK, browser(http.MethodPost, owner, env.Deps.Endpoints.Origin).Code)
	require.True(t, call("Changed input").IsError)
	require.False(t, call("Fixture category").IsError)
	require.False(t, call("Fixture category").IsError)
	count, err := env.System.Categories.Count(t.Context(), store.Categories.Where(store.Categories.Name.Eq("Fixture category")))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)

	req = httptest.NewRequest(http.MethodGet, config.MCPPath+"?receipt="+proposal.Receipt, nil)
	req.Header.Set("Authorization", "Bearer "+key.Key)
	response = httptest.NewRecorder()
	host.Config.Handler.ServeHTTP(response, req)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"committed":true}`, response.Body.String())
}

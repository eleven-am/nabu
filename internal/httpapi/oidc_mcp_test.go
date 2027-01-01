package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

func TestTheProtectedResourceMetadataNamesTheIssuerAndTheScopes(t *testing.T) {
	f := newOIDCFixture(t, "")

	response := f.get("/.well-known/oauth-protected-resource/mcp")

	body := bodyOf(t, response)
	require.Equal(t, http.StatusOK, response.Code, body)
	var metadata struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &metadata))
	require.Equal(t, mcpResource, metadata.Resource)
	require.Equal(t, []string{f.provider.issuer}, metadata.AuthorizationServers)
	require.Equal(t, []string{"nabu:read", "nabu:write"}, metadata.ScopesSupported)
}

func (f oidcFixture) mcpStatus(token string) int {
	f.t.Helper()
	return f.do(f.t.Context(), http.MethodPost, "/mcp", bearer(token), "{}").Code
}

func TestAnAccessTokenOfAKnownUserReachesMCP(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.signedIn()

	require.Equal(t, http.StatusBadRequest, f.mcpStatus(f.provider.accessToken(nil, "at+jwt")), "an empty request is rejected by mcp, not by authentication")
}

func TestTheStandardProfileReadsTheAccessTokenTypeAsAMediaType(t *testing.T) {
	f := newOIDCFixtureWithProfile(t, "", config.ProfileStandard)
	f.signedIn()

	for _, typ := range []string{"at+jwt", "application/at+jwt"} {
		require.Equal(t, http.StatusBadRequest, f.mcpStatus(f.provider.accessToken(jwt.MapClaims{"subject_type": nil}, typ)))
	}
}

func TestAnAccessTokenThatDoesNotVerifyIsRefused(t *testing.T) {
	cases := map[string]string{}
	f := newOIDCFixture(t, "")
	f.signedIn()
	cases["another audience"] = f.provider.accessToken(jwt.MapClaims{"aud": []string{"https://other.test/mcp"}}, "at+jwt")
	cases["another issuer"] = f.provider.accessToken(jwt.MapClaims{"iss": "https://elsewhere.test/"}, "at+jwt")
	cases["the identity token type"] = f.provider.accessToken(nil, "JWT")
	cases["an expired token"] = f.provider.accessToken(jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}, "at+jwt")
	cases["no scope"] = f.provider.accessToken(jwt.MapClaims{"scope": ""}, "at+jwt")
	cases["garbage"] = "not-a-token"
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, f.mcpStatus(token))
		})
	}
}

func TestAnAccessTokenOfAnUnknownSubjectIsToldToSignInFirst(t *testing.T) {
	f := newOIDCFixture(t, "")

	response := f.do(t.Context(), http.MethodPost, "/mcp", bearer(f.provider.accessToken(jwt.MapClaims{"sub": "stranger"}, "at+jwt")), "{}")

	require.Equal(t, http.StatusForbidden, response.Code)
	require.Contains(t, bodyOf(t, response), "sign in to nabu in the browser first")
	require.Zero(t, countUsers(t, f.fixture))
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", bearer(b.token))
	return http.DefaultTransport.RoundTrip(r)
}

func (f oidcFixture) connectMCP(token string) *mcp.ClientSession {
	f.t.Helper()
	server := httptest.NewServer(f.handler)
	f.t.Cleanup(server.Close)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             server.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: bearerTransport{token: token}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(f.t.Context(), transport, nil)
	require.NoError(f.t, err)
	return session
}

func TestTheReadScopeCannotWriteButTheWriteScopeCan(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.signedIn()
	arguments := map[string]any{"name": "Pets", "color": "amber", store.MCPRequestID: "oidc-fixture-write"}

	reader := f.connectMCP(f.provider.accessToken(jwt.MapClaims{"scope": "nabu:read"}, "at+jwt"))
	_, err := reader.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_category", Arguments: arguments})
	require.ErrorContains(t, err, "unknown tool")
	require.Zero(t, categoryCount(t, f.fixture))

	writer := f.connectMCP(f.provider.accessToken(jwt.MapClaims{"scope": "nabu:read nabu:write"}, "at+jwt"))
	created, err := writer.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_category", Arguments: arguments})
	require.NoError(t, err)
	require.False(t, created.IsError, "%+v", created.Content)
	require.EqualValues(t, 1, categoryCount(t, f.fixture))
}

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	sdk "github.com/eleven-am/isis-sdk/go"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	assertionHeader = "X-Nabu-Assertion"
	proxyIssuer     = "https://idp.test/"
	createCategory  = `mutation { createCategory(color: amber, name: "Pets") { id } }`
	proxyHostHeader = "nabu.test"
)

type stubAssertions map[string]store.ExternalIdentity

func (s stubAssertions) Verify(r *http.Request) (store.ExternalIdentity, error) {
	token := r.Header.Get(assertionHeader)
	if token == "" {
		return store.ExternalIdentity{}, sdk.ErrNoCredential
	}
	identity, ok := s[token]
	if !ok {
		return store.ExternalIdentity{}, errors.New("unknown assertion")
	}
	return identity, nil
}

func proxyAuth() config.Auth {
	return config.Auth{Mode: config.AuthProxy, AdminGroup: "nabu-admins", ReadScope: "nabu:read", WriteScope: "nabu:write", SignOutURL: "https://idp.test/sign-out"}
}

func trustedLoopback() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
}

type proxyFixture struct {
	*fixture
	assertions stubAssertions
}

func newProxyFixture(t *testing.T, auth config.Auth, trusted []netip.Prefix, lifetime time.Duration) proxyFixture {
	t.Helper()
	assertions := stubAssertions{}
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(auth), storetest.WithClockStart(time.Now())}, func(c *httpapi.Config) {
		c.Assertions = assertions
		c.Proxy = config.Proxy{AssertionHeader: assertionHeader, SocketLifetime: lifetime, AuthorizationServer: ""}
		c.TrustedProxies = trusted
		declared, err := mcpapi.NewCutoverHandler(c.App, c.Deps, c.Logger)
		require.NoError(t, err)
		c.MCP = declared
	})
	return proxyFixture{fixture: f, assertions: assertions}
}

func (f proxyFixture) assert(token string, identity store.ExternalIdentity) {
	identity.Issuer = proxyIssuer
	identity.EmailVerified = true
	identity.ValidUntil = f.env.Clock.Now().Add(time.Hour)
	f.assertions[token] = identity
}

func (f proxyFixture) graphQLAs(token, query string) *httptest.ResponseRecorder {
	f.t.Helper()
	headers := map[string]string{assertionHeader: token}
	return f.send(http.MethodPost, "/graphql", headers, f.graphQLBody(query))
}

func requireAnswered(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	body := bodyOf(t, response)
	require.Equal(t, http.StatusOK, response.Code, body)
	require.NotContains(t, body, `"errors"`)
}

func requireNotAnswered(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code == http.StatusOK {
		require.Contains(t, bodyOf(t, response), `"errors"`)
	}
}

func personIdentity(subject, email string) store.ExternalIdentity {
	return store.ExternalIdentity{Subject: subject, Email: email, Name: "Ada", BrowserSession: true}
}

func TestAnAssertionFromAnUntrustedPeerIsRefused(t *testing.T) {
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/graphql", strings.NewReader(f.graphQLBody(viewerQuery)))
	request.RemoteAddr = "198.51.100.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(config.IsisAssertionHeader, isisGraphQLAssertion(issuer, sdk.CredentialSession, auth.ReadScope))
	response := httptest.NewRecorder()

	f.handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusUnauthorized, response.Code)
	require.Zero(t, countUsers(t, f))
}

func TestATrustedPeerAssertionIsAnswered(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	f.assert("good", personIdentity("sub-1", "ada@example.test"))

	requireAnswered(t, f.graphQLAs("good", viewerQuery))
}

func TestAnAssertionThatDoesNotVerifyIsRefused(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)

	response := f.graphQLAs("forged", viewerQuery)

	require.Equal(t, http.StatusUnauthorized, response.Code)
}

func TestProxyModeIgnoresNabuCredentials(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	alice := f.env.AddUser(t, "alice", store.RoleAdmin)
	key, _ := f.apiKeyForInternal(alice)
	cookie := &http.Cookie{Name: sessionCookieName, Value: f.jwtFor(alice)}
	cases := map[string]map[string]string{
		"a session cookie":  {"Origin": publicURL, "Cookie": cookie.Name + "=" + cookie.Value},
		"a session bearer":  {"Authorization": bearer(f.jwtFor(alice))},
		"an api key bearer": {"Authorization": bearer(key)},
	}

	for name, headers := range cases {
		t.Run(name, func(t *testing.T) {
			response := f.send(http.MethodPost, "/graphql", headers, f.graphQLBody(viewerQuery))

			requireNotAnswered(t, response)
		})
	}
}

func (f proxyFixture) apiKeyForInternal(user storetest.TestUser) (string, golem.UUID) {
	f.t.Helper()
	key, err := credential.NewAPIKey()
	require.NoError(f.t, err)
	row, err := f.env.System.ApiKeys.Create(context.Background(), store.ApiKeys.Create(
		store.ApiKeys.UserID.Create(user.ID),
		store.ApiKeys.Name.Create("held"),
		store.ApiKeys.Scope.Create(store.ScopeReadWrite),
		store.ApiKeys.KeyHash.Create(key.Hash),
		store.ApiKeys.Prefix.Create(key.Prefix),
		store.ApiKeys.ExpiresAt.Create(f.env.Clock.Now().Add(time.Hour)),
	), store.ApiKeys.Select(store.ApiKeys.ID))
	require.NoError(f.t, err)
	id, _ := golem.Value(row, store.ApiKeys.ID).Get()
	return key.Raw, id
}

func TestAForeignOriginCannotRideTheAssertion(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(proxyAuth())}, func(c *httpapi.Config) {
		c.Assertions = assertionFailure{cause: sdk.ErrCrossOrigin}
	})

	response := f.send(http.MethodPost, "/graphql", map[string]string{assertionHeader: "good", "Origin": foreignOrigin}, f.graphQLBody(viewerQuery))

	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestTheFirstSignInLinksTheUserWithTheSameEmail(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	existing := f.env.AddUserWithEmail(t, "ada", store.RoleMember, "ada@example.test")
	f.assert("good", personIdentity("sub-1", "ada@example.test"))

	requireAnswered(t, f.graphQLAs("good", viewerQuery))
	requireAnswered(t, f.graphQLAs("good", viewerQuery))

	require.EqualValues(t, 1, countUsers(t, f.fixture))
	linked := userRow(t, f.fixture, existing.ID)
	require.Equal(t, "sub-1", linked.subject)
}

func TestANewPersonCreatesANewUser(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	f.env.AddUserWithEmail(t, "grace", store.RoleMember, "grace@example.test")
	f.assert("good", personIdentity("sub-1", "ada@example.test"))

	requireAnswered(t, f.graphQLAs("good", viewerQuery))

	require.EqualValues(t, 2, countUsers(t, f.fixture))
}

func TestTheAdminGroupGrantsAdministration(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	boss := personIdentity("sub-1", "boss@example.test")
	boss.Groups = []string{"nabu-admins"}
	f.assert("boss", boss)
	f.assert("staff", personIdentity("sub-2", "staff@example.test"))

	requireAnswered(t, f.graphQLAs("boss", viewerQuery))
	requireAnswered(t, f.graphQLAs("staff", viewerQuery))

	require.Equal(t, store.RoleAdmin, userBySubject(t, f.fixture, "sub-1").role)
	require.Equal(t, store.RoleMember, userBySubject(t, f.fixture, "sub-2").role)
}

func TestAMissingRequiredGroupIsForbidden(t *testing.T) {
	auth := proxyAuth()
	auth.RequiredGroup = "nabu-users"
	f := newProxyFixture(t, auth, trustedLoopback(), 10*time.Minute)
	outsider := personIdentity("sub-1", "ada@example.test")
	outsider.Groups = []string{"staff"}
	f.assert("outsider", outsider)

	response := f.graphQLAs("outsider", viewerQuery)

	require.Equal(t, http.StatusForbidden, response.Code)
	require.Zero(t, countUsers(t, f.fixture))
}

func TestAReadOnlyScopeCannotMutateButAFullScopeCan(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	readOnly := personIdentity("sub-1", "ada@example.test")
	readOnly.Scopes, readOnly.BrowserSession = []string{"nabu:read"}, false
	writer := personIdentity("sub-2", "grace@example.test")
	writer.Scopes, writer.BrowserSession = []string{"nabu:read", "nabu:write"}, false
	f.assert("read", readOnly)
	f.assert("write", writer)
	f.assert("browser", personIdentity("sub-3", "linus@example.test"))

	requireAnswered(t, f.graphQLAs("read", viewerQuery))
	requireNotAnswered(t, f.graphQLAs("read", createCategory))
	require.Zero(t, categoryCount(t, f.fixture))
	requireAnswered(t, f.graphQLAs("write", createCategory))
	requireAnswered(t, f.graphQLAs("browser", createCategory))
}

func TestSetupStatusExposesTheModeAndSignOutLink(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)

	response := f.send(http.MethodPost, "/graphql", nil, f.graphQLBody(`query { setupStatus { authMode signOutUrl needsAdmin } }`))

	body := bodyOf(t, response)
	require.Equal(t, http.StatusOK, response.Code, body)
	require.Contains(t, body, `"authMode":"proxy"`)
	require.Contains(t, body, `"signOutUrl":"https://idp.test/sign-out"`)
}

func TestProxyModeSwitchesOffPasswordAndOAuthRoutes(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, httpapi.SessionPath},
		{http.MethodPost, httpapi.SignUpPath},
		{http.MethodDelete, httpapi.SessionPath},
		{http.MethodPost, "/oauth/token"},
		{http.MethodGet, "/.well-known/oauth-authorization-server"},
		{http.MethodGet, "/.well-known/oauth-protected-resource/mcp"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := f.send(route.method, route.path, map[string]string{"Origin": publicURL}, `{"username":"alice","password":"`+storetest.Password+`"}`)

			require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.Code)
			require.Empty(t, response.Result().Cookies())
		})
	}
}

func TestTheProtectedResourceMetadataIsServedOnlyWithAnAuthorizationServer(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(proxyAuth())}, func(c *httpapi.Config) {
		c.Proxy = config.Proxy{AssertionHeader: assertionHeader, SocketLifetime: time.Minute, AuthorizationServer: "https://as.test"}
		c.TrustedProxies = trustedLoopback()
	})

	response := f.get("/.well-known/oauth-protected-resource/mcp")

	body := bodyOf(t, response)
	require.Equal(t, http.StatusOK, response.Code, body)
	require.Contains(t, body, `"authorization_servers":["https://as.test"]`)
	require.Contains(t, body, `nabu:write`)
}

func TestALiveConnectionEndsWhenTheSocketLifetimeElapses(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 2*time.Second)
	f.assert("good", personIdentity("sub-1", "ada@example.test"))
	server := startLiveServer(t, f.fixture)

	open := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}, assertionHeader: {"good"}})

	require.Equal(t, "connection_ack", server.acknowledged(t, open))
	require.Equal(t, liveUnauthenticated, closeCodeOf(t, open, 8*time.Second))
}

func TestALiveConnectionWithoutAnAssertionIsRefused(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), time.Minute)
	server := startLiveServer(t, f.fixture)

	conn := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}})

	require.Equal(t, liveUnauthenticated, server.initialise(t, conn))
}

type assertionTransport struct{ token string }

func (a assertionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(assertionHeader, a.token)
	r.Header.Set("Authorization", "Bearer fixture-"+a.token)
	return http.DefaultTransport.RoundTrip(r)
}

func connectMCP(t *testing.T, f proxyFixture, token string) (*mcp.ClientSession, error) {
	t.Helper()
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             server.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: assertionTransport{token: token}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	return mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), transport, nil)
}

func TestMCPTakesItsPrincipalAndScopeFromTheAssertion(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	readOnly := personIdentity("sub-1", "ada@example.test")
	readOnly.Scopes, readOnly.BrowserSession = []string{"nabu:read"}, false
	writer := personIdentity("sub-2", "grace@example.test")
	writer.Scopes, writer.BrowserSession = []string{"nabu:write"}, false
	f.assert("read", readOnly)
	f.assert("write", writer)
	f.assert("browser", personIdentity("sub-3", "linus@example.test"))

	reader, err := connectMCP(t, f, "read")
	require.NoError(t, err)
	readTools, err := reader.ListTools(t.Context(), nil)
	require.NoError(t, err)
	for _, tool := range readTools.Tools {
		require.NotEqual(t, "create_category", tool.Name)
	}

	author, err := connectMCP(t, f, "write")
	require.NoError(t, err)
	writeTools, err := author.ListTools(t.Context(), nil)
	require.NoError(t, err)
	foundWrite := false
	for _, tool := range writeTools.Tools {
		foundWrite = foundWrite || tool.Name == "create_category"
	}
	require.True(t, foundWrite)
	applied, err := author.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "create_category", Arguments: map[string]any{"name": "Pets", "color": "amber", store.MCPRequestID: "proxy-fixture"},
	})
	require.NoError(t, err)
	require.False(t, applied.IsError, "%+v", applied.Content)

	_, err = connectMCP(t, f, "browser")
	require.Error(t, err, "an assertion with no scope claim is not enough for mcp")
	_, err = connectMCP(t, f, "forged")
	require.Error(t, err)
	require.False(t, strings.Contains(err.Error(), "panic"))
}

type assertionFailure struct{ cause error }

func (failure assertionFailure) Verify(*http.Request) (store.ExternalIdentity, error) {
	return store.ExternalIdentity{}, failure.cause
}

func TestUnavailableSigningKeysAreAServerFailureAndNotARejectedCredential(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(proxyAuth())}, func(c *httpapi.Config) {
		c.Assertions = assertionFailure{cause: identity.ErrUnavailable}
		c.Proxy = config.Proxy{AssertionHeader: assertionHeader, SocketLifetime: time.Minute}
		c.TrustedProxies = trustedLoopback()
	})

	response := f.send(http.MethodPost, "/graphql", map[string]string{assertionHeader: "good"}, f.graphQLBody(viewerQuery))

	require.Equal(t, http.StatusInternalServerError, response.Code)
}

func categoryCount(t *testing.T, f *fixture) int64 {
	t.Helper()
	count, err := f.env.System.Categories.Count(context.Background(), store.Categories.Where(store.Categories.Name.Eq("Pets")))
	require.NoError(t, err)
	return count
}

type linkedUser struct {
	role    store.Role
	subject string
}

func countUsers(t *testing.T, f *fixture) int64 {
	t.Helper()
	count, err := f.env.System.Users.Count(context.Background())
	require.NoError(t, err)
	return count
}

func userRow(t *testing.T, f *fixture, id golem.UUID) linkedUser {
	t.Helper()
	row, err := f.env.System.Users.FindUnique(context.Background(), store.Users.ByID.Value(id), store.Users.Select(store.Users.Role, store.Users.ExternalSubject))
	require.NoError(t, err)
	return rowOf(row)
}

func userBySubject(t *testing.T, f *fixture, subject string) linkedUser {
	t.Helper()
	row, found, err := f.env.System.Users.FindFirst(context.Background(), store.Users.Where(store.Users.ExternalSubject.Eq(subject)), store.Users.Select(store.Users.Role, store.Users.ExternalSubject))
	require.NoError(t, err)
	require.True(t, found, "no user linked to %s", subject)
	return rowOf(row)
}

func rowOf(row golem.Row[store.User]) linkedUser {
	role, _ := golem.Value(row, store.Users.Role).Get()
	subject, _ := golem.Value(row, store.Users.ExternalSubject).Get()
	return linkedUser{role: role, subject: subject}
}

func TestAScopedCredentialWithoutNabuScopesGrantsNoAccess(t *testing.T) {
	f := newProxyFixture(t, proxyAuth(), trustedLoopback(), 10*time.Minute)
	scopeless := personIdentity("sub-1", "ada@example.test")
	scopeless.BrowserSession = false
	f.assert("scopeless", scopeless)

	response := f.graphQLAs("scopeless", viewerQuery)

	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestAnUpgradeLastsTheSocketLifetimeWhileOtherRequestsKeepTheAssertionExpiry(t *testing.T) {
	const assertionLife = 90 * time.Second
	assertions := stubAssertions{}
	var remaining time.Duration
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(proxyAuth()), storetest.WithClockStart(time.Now())}, func(c *httpapi.Config) {
		c.Assertions = assertions
		c.Proxy = config.Proxy{AssertionHeader: assertionHeader, SocketLifetime: 10 * time.Minute}
		c.TrustedProxies = trustedLoopback()
		c.GraphQL = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			deadline, _ := r.Context().Deadline()
			remaining = time.Until(deadline)
			w.WriteHeader(http.StatusNoContent)
		})
	})
	identity := personIdentity("sub-1", "ada@example.test")
	identity.Issuer, identity.ValidUntil = proxyIssuer, f.env.Clock.Now().Add(assertionLife)
	assertions["isis"] = identity
	upgrade := map[string]string{assertionHeader: "isis", "Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="}

	f.send(http.MethodGet, "/graphql", upgrade, "")
	socket := remaining
	f.send(http.MethodPost, "/graphql", map[string]string{assertionHeader: "isis"}, "{}")
	request := remaining

	require.Greater(t, socket, 9*time.Minute)
	require.LessOrEqual(t, request, assertionLife)
}

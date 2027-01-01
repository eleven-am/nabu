package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	sdk "github.com/eleven-am/isis-sdk/go"
	"github.com/eleven-am/isis-sdk/go/isistest"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func newIsisProxyFixture(t *testing.T, auth config.Auth, options ...fixtureOption) (*fixture, *isistest.Server) {
	t.Helper()
	auth.Profile = config.ProfileIsis
	auth.BrowserReadScope = "nabu:browser.read"
	auth.BrowserWriteScope = browserWriteScope
	auth.BrowserAdminScope = browserAdminScope
	start := time.Now()
	issuer := isistest.NewServer(t)
	configure := func(c *httpapi.Config) {
		c.Proxy = config.Proxy{
			Issuer: issuer.URL(), Audience: publicURL, AssertionHeader: config.IsisAssertionHeader,
			SocketLifetime: 10 * time.Minute,
		}
		c.TrustedProxies = trustedLoopback()
		cfg := config.Config{Auth: auth, Proxy: c.Proxy, Endpoints: c.Deps.Endpoints, TrustedProxies: c.TrustedProxies}
		gate, err := identity.OpenGate(t.Context(), cfg, issuer.HTTPClient(), time.Now)
		require.NoError(t, err)
		c.Assertions = gate
		c.GateBinding, err = gate.Bind(c.System, auth, c.Logger)
		require.NoError(t, err)
	}
	f := newFixtureWithStoreOptions(t, []storetest.Option{
		storetest.WithAuth(auth), storetest.WithClockStart(start),
	}, append([]fixtureOption{configure}, options...)...)
	return f, issuer
}

func TestIsisGateSessionLinksAnExistingUser(t *testing.T) {
	const (
		email   = "ada@example.test"
		subject = "isis-user-1"
		path    = "/graphql"
	)
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	existing := f.env.AddUserWithEmail(t, "ada", store.RoleMember, email)
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: subject, Kind: sdk.SubjectUser, Credential: sdk.CredentialSession,
		Scopes: []string{auth.ReadScope}, Person: &sdk.Person{Email: email, EmailVerified: true},
	}, http.MethodPost, publicURL+path)

	response := f.send(http.MethodPost, path+"?trace=fixture", map[string]string{config.IsisAssertionHeader: assertion}, f.graphQLBody(viewerQuery))

	requireAnswered(t, response)
	require.EqualValues(t, 1, countUsers(t, f))
	require.Equal(t, subject, userRow(t, f, existing.ID).subject)
}

func TestIsisGateRefusesABrowserSessionWithoutANabuEntitlement(t *testing.T) {
	f, issuer := newIsisProxyFixture(t, proxyAuth())
	for name, scopes := range map[string][]string{"no scopes": nil, "unrelated scope": {"openid"}, "admin alone": {browserAdminScope}} {
		t.Run(name, func(t *testing.T) {
			assertion := isisGraphQLAssertion(issuer, sdk.CredentialSession, scopes...)

			response := f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: assertion}, f.graphQLBody(viewerQuery))

			require.Equal(t, http.StatusForbidden, response.Code, bodyOf(t, response))
			require.Zero(t, countUsers(t, f))
		})
	}
}

func TestIsisGateAppliesTheOriginCheckToBrowserSessions(t *testing.T) {
	for _, test := range []struct {
		name       string
		credential sdk.Credential
		status     int
	}{
		{name: "browser session is refused", credential: sdk.CredentialSession, status: http.StatusUnauthorized},
		{name: "OAuth credential is admitted", credential: sdk.CredentialOAuth, status: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			auth := proxyAuth()
			f, issuer := newIsisProxyFixture(t, auth)
			assertion := isisGraphQLAssertion(issuer, test.credential, auth.ReadScope)

			response := f.send(http.MethodPost, "/graphql", map[string]string{
				config.IsisAssertionHeader: assertion, "Origin": "https://elsewhere.test",
			}, f.graphQLBody(viewerQuery))

			require.Equal(t, test.status, response.Code, bodyOf(t, response))
		})
	}
}

func isisGraphQLAssertion(issuer *isistest.Server, credential sdk.Credential, scopes ...string) string {
	return issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "isis-user-1", Kind: sdk.SubjectUser, Credential: credential,
		Scopes: scopes, Person: &sdk.Person{Email: "ada@example.test", EmailVerified: true},
	}, http.MethodPost, publicURL+"/graphql")
}

func TestIsisGateEnforcesTheBrowserEntitlementScope(t *testing.T) {
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	body := f.graphQLBody(createCategory)
	read := isisGraphQLAssertion(issuer, sdk.CredentialSession, "nabu:browser.read")
	readAgain := isisGraphQLAssertion(issuer, sdk.CredentialSession, "nabu:browser.read")
	write := isisGraphQLAssertion(issuer, sdk.CredentialSession, "nabu:browser.write")

	requireAnswered(t, f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: read}, f.graphQLBody(viewerQuery)))
	requireNotAnswered(t, f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: readAgain}, body))
	require.Zero(t, categoryCount(t, f))
	requireAnswered(t, f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: write}, body))
	require.EqualValues(t, 1, categoryCount(t, f))
}

func TestIsisGateRefusesABrowserOnlyOAuthGrantOnMCP(t *testing.T) {
	const path = "/mcp"
	f, issuer := newIsisProxyFixture(t, proxyAuth())
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "isis-user-1", Kind: sdk.SubjectUser, Credential: sdk.CredentialOAuth,
		Scopes: []string{"nabu:browser.write"}, Person: &sdk.Person{Email: "ada@example.test", EmailVerified: true},
	}, http.MethodPost, publicURL+path)

	response := f.send(http.MethodPost, path, map[string]string{config.IsisAssertionHeader: assertion}, "{}")

	require.Equal(t, http.StatusUnauthorized, response.Code, bodyOf(t, response))
	require.Zero(t, countUsers(t, f))
}

func TestIsisGateRefusesAServiceAssertionWithWriteScope(t *testing.T) {
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "fixture-service", Kind: sdk.SubjectService, Credential: sdk.CredentialOAuth,
		Scopes: []string{auth.WriteScope}, Service: &sdk.Service{Name: "Fixture service"},
	}, http.MethodPost, publicURL+"/graphql")

	response := f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: assertion}, f.graphQLBody(createCategory))

	require.Equal(t, http.StatusForbidden, response.Code, bodyOf(t, response))
	require.Zero(t, countUsers(t, f))
}

func TestIsisGateClosesALiveConnectionAtTheCredentialDeadline(t *testing.T) {
	const timeRemaining = 2 * time.Second
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	server := newLiveServer(t, f)
	claims := issuer.StandardClaims(publicURL, time.Minute)
	claims["sub"] = "isis-user-1"
	claims["subject_type"] = string(sdk.SubjectUser)
	claims["credential"] = string(sdk.CredentialSession)
	claims["email"] = "ada@example.test"
	claims["scope"] = auth.ReadScope
	claims["htm"] = http.MethodGet
	claims["htu"] = publicURL + "/graphql"
	claims["credential_exp"] = time.Now().Round(time.Second).Add(timeRemaining - 30*time.Second).Unix()
	assertion := issuer.Sign(isistest.TypeAssertion, claims)

	conn := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}, config.IsisAssertionHeader: {assertion}})

	require.Equal(t, "connection_ack", server.acknowledged(t, conn))
	require.Equal(t, liveUnauthenticated, closeCodeOf(t, conn, 10*time.Second))
}

func TestIsisGateAdmitsAScopedLiveSessionWithoutTheLegacyGroup(t *testing.T) {
	auth := proxyAuth()
	auth.RequiredGroup = "nabu-members"
	f, issuer := newIsisProxyFixture(t, auth)
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "isis-user-1", Kind: sdk.SubjectUser, Credential: sdk.CredentialSession,
		Scopes: []string{"nabu:browser.read"}, Person: &sdk.Person{Email: "ada@example.test"},
	}, http.MethodGet, publicURL+"/graphql")
	server := newLiveServer(t, f)

	conn := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}, config.IsisAssertionHeader: {assertion}})

	require.Equal(t, "connection_ack", server.acknowledged(t, conn))
	require.EqualValues(t, 1, countUsers(t, f))
}

func TestIsisMCPApprovalRequiresTheBrowserSessionAndOwnOrigin(t *testing.T) {
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth, func(c *httpapi.Config) {
		mcp, approval, err := mcpapi.NewCutoverHandlers(c.App, c.Deps, c.Logger)
		require.NoError(t, err)
		c.MCP, c.MCPApproval = mcp, approval
	})
	sign := func(method, path string, kind sdk.Credential, scopes ...string) string {
		return issuer.AssertionBoundTo(publicURL, sdk.Caller{
			Subject: "fixture-writer", Kind: sdk.SubjectUser, Credential: kind, Scopes: scopes,
			Person: &sdk.Person{Email: "writer@example.test", EmailVerified: true},
		}, method, publicURL+path)
	}
	const preparePath = "/mcp?action=prepare"
	response := f.send(http.MethodPost, preparePath, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodPost, preparePath, sdk.CredentialOAuth, auth.WriteScope),
		"Authorization":            "Bearer fixture-write-token",
	}, `{"tool":"create_category","arguments":{"name":"Fixture category","color":"ash"}}`)
	require.Equal(t, http.StatusCreated, response.Code, bodyOf(t, response))
	var prepared struct {
		Receipt string `json:"receipt"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &prepared))
	require.NotEmpty(t, prepared.Receipt)

	path := httpapi.MCPApprovalPath + prepared.Receipt
	response = f.send(http.MethodGet, path, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodGet, path, sdk.CredentialSession, browserWriteScope),
	}, "")
	require.Equal(t, http.StatusOK, response.Code, bodyOf(t, response))
	require.Contains(t, response.Body.String(), "Fixture category")

	response = f.send(http.MethodPost, path, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodPost, path, sdk.CredentialSession, browserWriteScope),
	}, "")
	require.Equal(t, http.StatusForbidden, response.Code)
	response = f.send(http.MethodPost, path, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodPost, path, sdk.CredentialOAuth, auth.WriteScope),
		"Origin":                   publicURL, "Authorization": "Bearer fixture-write-token",
	}, "")
	require.Equal(t, http.StatusNotFound, response.Code)
	response = f.send(http.MethodPost, path, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodPost, path, sdk.CredentialSession, browserWriteScope), "Origin": publicURL,
	}, "")
	require.Equal(t, http.StatusOK, response.Code, bodyOf(t, response))

	receiptPath := "/mcp?receipt=" + prepared.Receipt
	response = f.send(http.MethodGet, receiptPath, map[string]string{
		config.IsisAssertionHeader: sign(http.MethodGet, receiptPath, sdk.CredentialOAuth, auth.WriteScope),
		"Authorization":            "Bearer another-fixture-write-token",
	}, "")
	require.Equal(t, http.StatusNotFound, response.Code)
}

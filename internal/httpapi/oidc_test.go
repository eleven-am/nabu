package httpapi_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	oidcClientID   = "nabu-client"
	oidcFlowCookie = "__Host-isis_flow"
	oidcKeyID      = "key-1"
	oidcBasePath   = "/application/o/nabu"
	oidcAdminGroup = "nabu-admins"
	mcpResource    = publicURL + "/mcp"

	oidcSessionMaxAge = 3 * time.Hour
)

type authorization struct {
	nonce     string
	challenge string
}

type fakeProvider struct {
	t      *testing.T
	server *httptest.Server
	key    *rsa.PrivateKey
	issuer string

	mu          sync.Mutex
	authorized  map[string]authorization
	idToken     jwt.MapClaims
	nonceOffset string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	p := &fakeProvider{t: t, key: key, authorized: map[string]authorization{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+oidcBasePath+"/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /jwks", p.keys)
	mux.HandleFunc("POST /token", p.token)
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	p.issuer = p.server.URL + oidcBasePath
	return p
}

func (p *fakeProvider) discovery(w http.ResponseWriter, _ *http.Request) {
	_ = json.NewEncoder(w).Encode(map[string]string{
		"issuer":                 p.issuer,
		"authorization_endpoint": p.server.URL + "/authorize",
		"token_endpoint":         p.server.URL + "/token",
		"jwks_uri":               p.server.URL + "/jwks",
		"end_session_endpoint":   p.server.URL + "/end-session",
	})
}

func (p *fakeProvider) keys(w http.ResponseWriter, _ *http.Request) {
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": oidcKeyID,
		"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

func (p *fakeProvider) token(w http.ResponseWriter, r *http.Request) {
	require.NoError(p.t, r.ParseForm())
	p.mu.Lock()
	granted, known := p.authorized[r.PostForm.Get("code")]
	p.mu.Unlock()
	digest := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !known || base64.RawURLEncoding.EncodeToString(digest[:]) != granted.challenge {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	nonce := granted.nonce + p.nonceOffset
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "opaque", "token_type": "Bearer", "id_token": p.sign(p.identityClaims(nonce), "JWT")})
}

func (p *fakeProvider) identityClaims(nonce string) jwt.MapClaims {
	claims := jwt.MapClaims{
		"iss": p.issuer, "aud": oidcClientID, "sub": "sub-1", "nonce": nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"email": "ada@example.test", "email_verified": true, "name": "Ada", "sid": "session-1",
	}
	for name, value := range p.idToken {
		if value == nil {
			delete(claims, name)
			continue
		}
		claims[name] = value
	}
	return claims
}

func (p *fakeProvider) sign(claims jwt.MapClaims, typ string) string {
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = oidcKeyID
	token.Header["typ"] = typ
	signed, err := token.SignedString(p.key)
	require.NoError(p.t, err)
	return signed
}

func (p *fakeProvider) authorize(location string) string {
	p.t.Helper()
	target, err := url.Parse(location)
	require.NoError(p.t, err)
	query := target.Query()
	require.Equal(p.t, p.server.URL+"/authorize", target.Scheme+"://"+target.Host+target.Path)
	require.Equal(p.t, "S256", query.Get("code_challenge_method"))
	require.Equal(p.t, oidcClientID, query.Get("client_id"))
	require.Equal(p.t, publicURL+config.OIDCCallbackPath, query.Get("redirect_uri"))
	code := "code-" + query.Get("state")
	p.mu.Lock()
	p.authorized[code] = authorization{nonce: query.Get("nonce"), challenge: query.Get("code_challenge")}
	p.mu.Unlock()
	return code
}

func (p *fakeProvider) accessToken(claims jwt.MapClaims, typ string) string {
	base := jwt.MapClaims{
		"iss": p.issuer, "aud": []string{mcpResource}, "sub": "sub-1", "subject_type": "user",
		"iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Hour).Unix(), "scope": "nabu:read nabu:write",
	}
	for name, value := range claims {
		base[name] = value
	}
	return p.sign(base, typ)
}

type oidcFixture struct {
	*fixture
	provider *fakeProvider
}

func oidcAuth(required, issuer string) config.Auth {
	endpoints := config.NewEndpoints(publicURL)
	return config.Auth{
		Mode: config.AuthOIDC, AdminGroup: oidcAdminGroup, RequiredGroup: required,
		ReadScope: "nabu:read", WriteScope: "nabu:write",
		SignInURL: endpoints.OIDCStart, SignOutURL: endpoints.OIDCSignOut, ProviderName: "Acme SSO",
		ExternalIssuer: issuer, SessionMaxAge: oidcSessionMaxAge,
	}
}

func newOIDCFixture(t *testing.T, required string) oidcFixture {
	t.Helper()
	return newOIDCFixtureWithProfile(t, required, config.ProfileIsis)
}

func newOIDCFixtureWithProfile(t *testing.T, required string, profile config.AuthProfile) oidcFixture {
	t.Helper()
	provider := newFakeProvider(t)
	settings := config.OIDC{
		Issuer: provider.issuer, ClientID: oidcClientID, ClientSecret: "secret",
		Scopes: []string{"openid", "profile", "email", "groups"}, GroupsClaim: []string{"groups"},
		RedirectURL: publicURL + config.OIDCCallbackPath,
	}
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithAuth(oidcAuth(required, provider.issuer)), storetest.WithClockStart(time.Now())}, func(c *httpapi.Config) {
		party, err := identity.OpenRelyingParty(t.Context(), profile, settings, mcpResource, c.Deps.Sealer, provider.server.Client(), time.Now)
		require.NoError(t, err)
		c.BrowserSignIn, c.Assertions, c.OIDC = party, party, settings
		c.MCP = mcpapi.NewHandler(c.App, c.Logger)
	})
	return oidcFixture{fixture: f, provider: provider}
}

type signInAttempt struct {
	start    *httptest.ResponseRecorder
	callback *httptest.ResponseRecorder
}

func (f oidcFixture) signIn(state func(string) string) signInAttempt {
	f.t.Helper()
	start := f.send(http.MethodGet, config.OIDCStartPath, nil, "")
	require.Equal(f.t, http.StatusFound, start.Code)
	flow := cookieNamed(f.t, start, oidcFlowCookie)
	location := start.Header().Get("Location")
	code := f.provider.authorize(location)
	returned := url.Values{"code": {code}, "state": {state(stateOf(f.t, location))}}
	callback := f.send(http.MethodGet, config.OIDCCallbackPath+"?"+returned.Encode(), map[string]string{"Cookie": flow.Name + "=" + flow.Value}, "")
	return signInAttempt{start: start, callback: callback}
}

func stateOf(t *testing.T, location string) string {
	t.Helper()
	return queryOf(t, location).Get("state")
}

func same(state string) string { return state }

func (f oidcFixture) signedIn() *http.Cookie {
	f.t.Helper()
	attempt := f.signIn(same)
	require.Equal(f.t, "/", attempt.callback.Header().Get("Location"), f.logs.String())
	return cookieNamed(f.t, attempt.callback, sessionCookieName)
}

func (f oidcFixture) graphQLWith(cookie *http.Cookie, query string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.send(http.MethodPost, "/graphql", map[string]string{"Origin": publicURL, "Cookie": cookie.Name + "=" + cookie.Value}, f.graphQLBody(query))
}

func requireRefused(t *testing.T, attempt signInAttempt, code string) {
	t.Helper()
	require.Equal(t, http.StatusSeeOther, attempt.callback.Code)
	require.Equal(t, "/?sso_error="+code, attempt.callback.Header().Get("Location"))
	for _, cookie := range attempt.callback.Result().Cookies() {
		require.NotEqual(t, sessionCookieName, cookie.Name, "a refused sign-in must not start a session")
	}
}

func TestTheStartRedirectsWithPKCEAndKeepsTheAttemptInASealedHttpOnlyCookie(t *testing.T) {
	f := newOIDCFixture(t, "")

	start := f.send(http.MethodGet, config.OIDCStartPath, nil, "")

	require.Equal(t, http.StatusFound, start.Code)
	query := queryOf(t, start.Header().Get("Location"))
	require.NotEmpty(t, query.Get("state"))
	require.NotEmpty(t, query.Get("nonce"))
	require.Equal(t, "S256", query.Get("code_challenge_method"))
	require.Equal(t, "openid profile email groups", query.Get("scope"))
	flow := cookieNamed(t, start, oidcFlowCookie)
	require.True(t, flow.HttpOnly)
	require.True(t, flow.Secure)
	require.NotContains(t, flow.Value, query.Get("state"))
}

func queryOf(t *testing.T, location string) url.Values {
	t.Helper()
	target, err := url.Parse(location)
	require.NoError(t, err)
	return target.Query()
}

func TestASignInStartsASessionThatTheGraphQLAPIAccepts(t *testing.T) {
	f := newOIDCFixture(t, "")

	session := f.signedIn()

	require.True(t, session.HttpOnly)
	requireAnswered(t, f.graphQLWith(session, viewerQuery))
	require.EqualValues(t, 1, countUsers(t, f.fixture))
	require.Equal(t, "sub-1", userBySubject(t, f.fixture, "sub-1").subject)
}

func TestAStateThatIsNotTheStartedOneIsRefused(t *testing.T) {
	f := newOIDCFixture(t, "")

	attempt := f.signIn(func(string) string { return "forged" })

	requireRefused(t, attempt, "invalid_state")
	require.Zero(t, countUsers(t, f.fixture))
}

func TestACallbackWithoutTheFlowCookieIsRefused(t *testing.T) {
	f := newOIDCFixture(t, "")

	response := f.send(http.MethodGet, config.OIDCCallbackPath+"?code=x&state=y", nil, "")

	require.Equal(t, "/?sso_error=invalid_state", response.Header().Get("Location"))
}

func TestAProviderDenialIsReportedWithoutLeakingItsReason(t *testing.T) {
	f := newOIDCFixture(t, "")
	start := f.send(http.MethodGet, config.OIDCStartPath, nil, "")
	flow := cookieNamed(t, start, oidcFlowCookie)
	returned := url.Values{"error": {"access_denied"}, "error_description": {"secret detail"}, "state": {stateOf(t, start.Header().Get("Location"))}}

	response := f.send(http.MethodGet, config.OIDCCallbackPath+"?"+returned.Encode(), map[string]string{"Cookie": flow.Name + "=" + flow.Value}, "")

	require.Equal(t, "/?sso_error=provider_denied", response.Header().Get("Location"))
}

func TestAnIdentityTokenThatDoesNotVerifyIsRefused(t *testing.T) {
	cases := map[string]func(*fakeProvider){
		"a nonce that was not sent": func(p *fakeProvider) { p.nonceOffset = "-other" },
		"a verified flag as text":   func(p *fakeProvider) { p.idToken = jwt.MapClaims{"email_verified": "true"} },
		"another issuer":            func(p *fakeProvider) { p.idToken = jwt.MapClaims{"iss": "https://elsewhere.test/"} },
		"another audience":          func(p *fakeProvider) { p.idToken = jwt.MapClaims{"aud": "another-client"} },
		"an expired token":          func(p *fakeProvider) { p.idToken = jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()} },
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			f := newOIDCFixture(t, "")
			corrupt(f.provider)

			attempt := f.signIn(same)

			requireRefused(t, attempt, "sign_in_failed")
			require.Zero(t, countUsers(t, f.fixture))
		})
	}
}

func TestAnEmailTheProviderDoesNotVouchForDoesNotLinkAnExistingAccount(t *testing.T) {
	cases := map[string]jwt.MapClaims{
		"absent":   {"email_verified": nil},
		"not true": {"email_verified": false},
	}
	for name, claims := range cases {
		t.Run(name, func(t *testing.T) {
			f := newOIDCFixture(t, "")
			existing := f.env.AddUserWithEmail(t, "ada", store.RoleMember, "ada@example.test")
			f.provider.idToken = claims

			f.signedIn()

			require.EqualValues(t, 2, countUsers(t, f.fixture))
			require.Empty(t, userRow(t, f.fixture, existing.ID).subject)
		})
	}
}

func TestAnEmailTheProviderVouchesForLinksTheExistingAccount(t *testing.T) {
	f := newOIDCFixture(t, "")
	existing := f.env.AddUserWithEmail(t, "ada", store.RoleMember, "ada@example.test")

	f.signedIn()

	require.EqualValues(t, 1, countUsers(t, f.fixture))
	require.Equal(t, "sub-1", userRow(t, f.fixture, existing.ID).subject)
}

func TestAMissingRequiredGroupRefusesTheSignIn(t *testing.T) {
	f := newOIDCFixture(t, "nabu-users")
	f.provider.idToken = jwt.MapClaims{"groups": []string{"staff"}}

	attempt := f.signIn(same)

	requireRefused(t, attempt, "access_refused")
	require.Zero(t, countUsers(t, f.fixture))
}

func TestTheAdminGroupMakesTheUserAnAdministrator(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.env.AddUser(t, "first", store.RoleAdmin)
	f.provider.idToken = jwt.MapClaims{"groups": []string{oidcAdminGroup}}

	f.signedIn()

	require.Equal(t, store.RoleAdmin, userBySubject(t, f.fixture, "sub-1").role)

	f.provider.idToken = jwt.MapClaims{"groups": []string{"staff"}, "sub": "sub-2", "email": "grace@example.test"}
	f.signedIn()

	require.Equal(t, store.RoleMember, userBySubject(t, f.fixture, "sub-2").role)
}

func TestSigningOutEndsTheSessionAndLeavesThroughTheProvider(t *testing.T) {
	f := newOIDCFixture(t, "")
	session := f.signedIn()

	response := f.send(http.MethodPost, config.OIDCSignOutPath, map[string]string{"Origin": publicURL, "Cookie": session.Name + "=" + session.Value}, "")

	require.Equal(t, http.StatusOK, response.Code)
	var left struct {
		Location string `json:"location"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodyOf(t, response)), &left))
	location, err := url.Parse(left.Location)
	require.NoError(t, err)
	require.Equal(t, f.provider.server.URL+"/end-session", location.Scheme+"://"+location.Host+location.Path)
	require.Equal(t, oidcClientID, location.Query().Get("client_id"))
	require.Equal(t, publicURL+"/", location.Query().Get("post_logout_redirect_uri"))
	require.Negative(t, cookieNamed(t, response, sessionCookieName).MaxAge)
	requireNotAnswered(t, f.graphQLWith(session, viewerQuery))
}

func TestSetupStatusPointsTheWebAtTheProvider(t *testing.T) {
	f := newOIDCFixture(t, "")

	response := f.send(http.MethodPost, "/graphql", nil, f.graphQLBody(`query { setupStatus { authMode signInUrl signOutUrl providerName needsAdmin } }`))

	body := bodyOf(t, response)
	require.Equal(t, http.StatusOK, response.Code, body)
	require.Contains(t, body, `"authMode":"oidc"`)
	require.Contains(t, body, `"signInUrl":"`+publicURL+config.OIDCStartPath+`"`)
	require.Contains(t, body, `"signOutUrl":"`+publicURL+config.OIDCSignOutPath+`"`)
	require.Contains(t, body, `"providerName":"Acme SSO"`)
	require.Contains(t, body, `"needsAdmin":false`)
}

func TestOIDCModeSwitchesOffPasswordAndOAuthRoutes(t *testing.T) {
	f := newOIDCFixture(t, "")
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, httpapi.SessionPath},
		{http.MethodPost, httpapi.SignUpPath},
		{http.MethodDelete, httpapi.SessionPath},
		{http.MethodPost, "/oauth/token"},
		{http.MethodGet, "/.well-known/oauth-authorization-server"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := f.send(route.method, route.path, map[string]string{"Origin": publicURL}, "{}")

			require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.Code)
		})
	}
}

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
	arguments := map[string]any{"name": "Pets", "color": "amber"}

	reader := f.connectMCP(f.provider.accessToken(jwt.MapClaims{"scope": "nabu:read"}, "at+jwt"))
	denied, err := reader.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_category", Arguments: arguments})
	require.NoError(t, err)
	require.True(t, denied.IsError)
	require.Zero(t, categoryCount(t, f.fixture))

	writer := f.connectMCP(f.provider.accessToken(jwt.MapClaims{"scope": "nabu:read nabu:write"}, "at+jwt"))
	created, err := writer.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_category", Arguments: arguments})
	require.NoError(t, err)
	require.False(t, created.IsError, "%+v", created.Content)
}

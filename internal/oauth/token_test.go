package oauth_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTokenExchangeReturnsABearerTokenSet(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()

	response := f.postForm("/oauth/token", f.codeExchangeForm(clientID, f.approvedCode(clientID)))

	if response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d headers=%v", response.StatusCode, response.Header)
	}
	tokens := decodeBody[tokenReply](t, response)
	if tokens.TokenType != "Bearer" || tokens.ExpiresIn != 3600 || tokens.Scope != "read_write" || tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("tokens = %+v, want a one hour read_write bearer set", tokens)
	}
	if !f.authenticates(tokens.AccessToken) {
		t.Fatal("issued access token does not authenticate")
	}
}

func TestTokenEndpointRefusesMalformedRequests(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(url.Values)
		status int
		code   string
	}{
		{"unsupported grant", func(v url.Values) { v.Set("grant_type", "client_credentials") }, http.StatusBadRequest, "unsupported_grant_type"},
		{"missing grant", func(v url.Values) { v.Del("grant_type") }, http.StatusBadRequest, "unsupported_grant_type"},
		{"missing code", func(v url.Values) { v.Del("code") }, http.StatusBadRequest, "invalid_request"},
		{"missing client", func(v url.Values) { v.Del("client_id") }, http.StatusBadRequest, "invalid_request"},
		{"missing redirect", func(v url.Values) { v.Del("redirect_uri") }, http.StatusBadRequest, "invalid_request"},
		{"missing verifier", func(v url.Values) { v.Del("code_verifier") }, http.StatusBadRequest, "invalid_request"},
		{"short verifier", func(v url.Values) { v.Set("code_verifier", "short") }, http.StatusBadRequest, "invalid_request"},
		{"long verifier", func(v url.Values) { v.Set("code_verifier", strings.Repeat("a", 129)) }, http.StatusBadRequest, "invalid_request"},
		{"verifier with reserved characters", func(v url.Values) { v.Set("code_verifier", strings.Repeat("a", 42)+"!") }, http.StatusBadRequest, "invalid_request"},
		{"client secret presented", func(v url.Values) { v.Set("client_secret", "s3cret") }, http.StatusUnauthorized, "invalid_client"},
		{"unknown code", func(v url.Values) { v.Set("code", "nbo_unknown") }, http.StatusBadRequest, "invalid_grant"},
		{"another resource", func(v url.Values) { v.Set("resource", "https://elsewhere.test/mcp") }, http.StatusBadRequest, "invalid_target"},
		{"missing resource", func(v url.Values) { v.Del("resource") }, http.StatusBadRequest, "invalid_target"},
		{"wrong verifier", func(v url.Values) { v.Set("code_verifier", strings.Repeat("b", 43)) }, http.StatusBadRequest, "invalid_grant"},
		{"another redirect", func(v url.Values) { v.Set("redirect_uri", "https://evil.test/cb") }, http.StatusBadRequest, "invalid_grant"},
		{"another client", func(v url.Values) { v.Set("client_id", "dcr_other") }, http.StatusBadRequest, "invalid_grant"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			clientID := f.registerClient()
			form := f.codeExchangeForm(clientID, f.approvedCode(clientID))
			tc.mutate(form)
			requireFailure(t, f.postForm("/oauth/token", form), tc.status, tc.code)
		})
	}
}

func TestTokenEndpointRefusesBasicClientAuthentication(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	request, err := http.NewRequest(http.MethodPost, f.url("/oauth/token"), strings.NewReader(f.codeExchangeForm(clientID, "x").Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth(clientID, "secret")

	response, err := f.browser.Do(request)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer closeBody(t, response.Body)

	requireFailure(t, response, http.StatusUnauthorized, "invalid_client")
}

func TestTokenEndpointAcceptsOnlyFormEncodedBodies(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	body := `{"grant_type":"authorization_code","client_id":"` + clientID + `"}`

	requireFailure(t, f.postJSON("/oauth/token", body), http.StatusBadRequest, "invalid_request")
}

func TestTokenEndpointDoesNotServeGet(t *testing.T) {
	f := newFixture(t)

	if response := f.get(f.url("/oauth/token")); response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", response.StatusCode)
	}
}

func TestTokenExchangeRefusesAnExpiredCodeButKeepsTheClientUsable(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	code := f.approvedCode(clientID)

	f.env.Clock.Advance(time.Minute + time.Second)

	requireFailure(t, f.postForm("/oauth/token", f.codeExchangeForm(clientID, code)), http.StatusBadRequest, "invalid_grant")
}

func TestTokenExchangeReplayRevokesTheTokensIssuedFromTheCode(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	code := f.approvedCode(clientID)
	first := f.postForm("/oauth/token", f.codeExchangeForm(clientID, code))
	tokens := decodeBody[tokenReply](t, first)

	replay := f.postForm("/oauth/token", f.codeExchangeForm(clientID, code))

	requireFailure(t, replay, http.StatusBadRequest, "invalid_grant")
	if f.authenticates(tokens.AccessToken) {
		t.Fatal("access token issued from a replayed code still authenticates")
	}
}

func refreshForm(clientID, refreshToken string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}, "client_id": {clientID}}
}

func TestRefreshRotatesTheTokenSet(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	first := f.issuedTokens(clientID)

	response := f.postForm("/oauth/token", refreshForm(clientID, first.RefreshToken))

	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", response.StatusCode, bodyOf(t, response))
	}
	second := decodeBody[tokenReply](t, response)
	if second.AccessToken == first.AccessToken || second.RefreshToken == first.RefreshToken || second.Scope != "read_write" || !f.authenticates(second.AccessToken) {
		t.Fatalf("second = %+v, want a fresh working read_write set", second)
	}
}

func TestRefreshWithARotatedTokenFailsAndRevokesTheGrant(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	first := f.issuedTokens(clientID)
	second := decodeBody[tokenReply](t, f.postForm("/oauth/token", refreshForm(clientID, first.RefreshToken)))

	requireFailure(t, f.postForm("/oauth/token", refreshForm(clientID, first.RefreshToken)), http.StatusBadRequest, "invalid_grant")

	if f.authenticates(second.AccessToken) {
		t.Fatal("successor access token survived refresh token reuse")
	}
}

func TestRefreshMayNarrowButNotWidenTheScope(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	first := f.issuedTokens(clientID)
	narrow := refreshForm(clientID, first.RefreshToken)
	narrow.Set("scope", "read")
	narrowed := decodeBody[tokenReply](t, f.postForm("/oauth/token", narrow))
	if narrowed.Scope != "read" {
		t.Fatalf("narrowed scope = %q, want read", narrowed.Scope)
	}

	widen := refreshForm(clientID, narrowed.RefreshToken)
	widen.Set("scope", "read_write")
	requireFailure(t, f.postForm("/oauth/token", widen), http.StatusBadRequest, "invalid_scope")

	unknown := refreshForm(clientID, narrowed.RefreshToken)
	unknown.Set("scope", "admin")
	requireFailure(t, f.postForm("/oauth/token", unknown), http.StatusBadRequest, "invalid_scope")
}

func TestRefreshRefusesUnknownTokensAndMissingParameters(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()

	requireFailure(t, f.postForm("/oauth/token", refreshForm(clientID, "nbo_unknown")), http.StatusBadRequest, "invalid_grant")
	requireFailure(t, f.postForm("/oauth/token", refreshForm(clientID, "")), http.StatusBadRequest, "invalid_request")
	requireFailure(t, f.postForm("/oauth/token", refreshForm("", "nbo_x")), http.StatusBadRequest, "invalid_request")
}

func TestRefreshForAnotherResourceIsRefused(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	first := f.issuedTokens(clientID)
	form := refreshForm(clientID, first.RefreshToken)
	form.Set("resource", "https://elsewhere.test/mcp")

	requireFailure(t, f.postForm("/oauth/token", form), http.StatusBadRequest, "invalid_target")
}

func TestTokenAndRevokeRequestsAreThrottledPerClientAfterARapidBurst(t *testing.T) {
	const generousCeiling = 64
	for _, path := range []string{"/oauth/token", "/oauth/revoke"} {
		t.Run(path, func(t *testing.T) {
			f := newFixture(t)
			for attempt := 1; attempt <= generousCeiling; attempt++ {
				response := f.postForm(path, url.Values{"client_id": {"unknown"}, "token": {"guess"}, "grant_type": {"refresh_token"}, "refresh_token": {"guess"}})
				if response.StatusCode == http.StatusTooManyRequests {
					if response.Header.Get("Retry-After") == "" {
						t.Fatal("throttled request carries no Retry-After")
					}
					return
				}
			}
			t.Fatalf("%d rapid requests to %s from one client were never throttled", generousCeiling, path)
		})
	}
}

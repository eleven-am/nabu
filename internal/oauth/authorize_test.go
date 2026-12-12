package oauth_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func requireClientError(t *testing.T, response *http.Response, wantCode, state string, f *fixture) {
	t.Helper()
	if response.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want a redirect carrying the error (body %q)", response.StatusCode, bodyOf(t, response))
	}
	location := locationOf(t, response)
	query := location.Query()
	if location.Host != "claude.ai" || query.Get("error") != wantCode || query.Get("state") != state || query.Get("iss") != f.web.URL || query.Get("error_description") == "" {
		t.Fatalf("redirect = %s, want error=%s state=%s iss=%s on the client's redirect uri", location, wantCode, state, f.web.URL)
	}
}

func TestAuthorizeSendsTheBrowserToConsentWithAPendingRequest(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()

	response := f.authorize(f.authorizeValues(clientID))

	if response.StatusCode != http.StatusFound {
		t.Fatalf("status = %d: %s", response.StatusCode, bodyOf(t, response))
	}
	location := locationOf(t, response)
	if location.Scheme+"://"+location.Host+location.Path != f.url("/consent") || location.Query().Get("request") == "" {
		t.Fatalf("redirect = %s, want the consent route with a request handle", location)
	}
}

func TestAuthorizeNeverRedirectsToAnUnverifiedClient(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	cases := map[string]struct {
		mutate func(url.Values)
		reason string
	}{
		"unknown client":               {func(v url.Values) { v.Set("client_id", "dcr_unknown") }, "client_unknown"},
		"missing client":               {func(v url.Values) { v.Del("client_id") }, "client_unknown"},
		"unregistered redirect":        {func(v url.Values) { v.Set("redirect_uri", "https://evil.test/cb") }, "redirect_unregistered"},
		"missing redirect":             {func(v url.Values) { v.Del("redirect_uri") }, "redirect_unregistered"},
		"redirect with extra path":     {func(v url.Values) { v.Set("redirect_uri", callbackURL+"/extra") }, "redirect_unregistered"},
		"http downgrade of a redirect": {func(v url.Values) { v.Set("redirect_uri", strings.Replace(callbackURL, "https", "http", 1)) }, "redirect_unregistered"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			values := f.authorizeValues(clientID)
			tc.mutate(values)

			response := f.authorize(values)

			location := locationOf(t, response)
			if response.StatusCode != http.StatusSeeOther || location.Path != "/consent/error" || location.Query().Get("reason") != tc.reason || location.Host != strings.TrimPrefix(f.web.URL, "https://") {
				t.Fatalf("status=%d location=%s, want a 303 to this server's error route with reason %s", response.StatusCode, location, tc.reason)
			}
		})
	}
}

func TestAuthorizeReportsRequestErrorsToTheClientWithStateAndIssuer(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	cases := []struct {
		name   string
		mutate func(url.Values)
		code   string
	}{
		{"token response type", func(v url.Values) { v.Set("response_type", "token") }, "unsupported_response_type"},
		{"missing response type", func(v url.Values) { v.Del("response_type") }, "unsupported_response_type"},
		{"missing code challenge", func(v url.Values) { v.Del("code_challenge") }, "invalid_request"},
		{"plain challenge method", func(v url.Values) { v.Set("code_challenge_method", "plain") }, "invalid_request"},
		{"missing challenge method", func(v url.Values) { v.Del("code_challenge_method") }, "invalid_request"},
		{"malformed challenge", func(v url.Values) { v.Set("code_challenge", "short") }, "invalid_request"},
		{"missing resource", func(v url.Values) { v.Del("resource") }, "invalid_target"},
		{"another resource", func(v url.Values) { v.Set("resource", "https://elsewhere.test/mcp") }, "invalid_target"},
		{"unknown scope", func(v url.Values) { v.Set("scope", "read admin") }, "invalid_scope"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := f.authorizeValues(clientID)
			tc.mutate(values)
			requireClientError(t, f.authorize(values), tc.code, "state-xyz", f)
		})
	}
}

func TestAuthorizeMatchesLoopbackRedirectsIgnoringThePort(t *testing.T) {
	f := newFixture(t)
	registered := f.postJSON("/oauth/register", `{"redirect_uris":["http://127.0.0.1/callback"],"client_name":"Claude Code"}`)
	clientID := decodeBody[struct {
		ClientID string `json:"client_id"`
	}](t, registered).ClientID
	values := f.authorizeValues(clientID)

	values.Set("redirect_uri", "http://127.0.0.1:53124/callback")
	if response := f.authorize(values); response.StatusCode != http.StatusFound || locationOf(t, response).Path != "/consent" {
		t.Fatalf("loopback with a port: status=%d, want consent redirect", response.StatusCode)
	}

	values.Set("redirect_uri", "http://127.0.0.1:53124/other")
	requireErrorPageRedirect(t, f.authorize(values), "redirect_unregistered")
}

func TestAuthorizeDefaultsToReadScope(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	values := f.authorizeValues(clientID)
	values.Del("scope")
	handle := locationOf(t, f.authorize(values)).Query().Get("request")

	view := decodeBody[consentRequestReply](t, f.consentRequest(handle))

	if view.RequestedScope != "read" {
		t.Fatalf("requested scope = %q, want read", view.RequestedScope)
	}
}

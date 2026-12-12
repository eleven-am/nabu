package oauth_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestRevokingAnAccessTokenStopsItAuthenticating(t *testing.T) {
	f := newFixture(t)
	tokens := f.issuedTokens(f.registerClient())

	response := f.postForm("/oauth/revoke", url.Values{"token": {tokens.AccessToken}, "token_type_hint": {"access_token"}})

	if response.StatusCode != http.StatusOK || f.authenticates(tokens.AccessToken) {
		t.Fatalf("status=%d authenticates=%v, want 200 and a dead token", response.StatusCode, f.authenticates(tokens.AccessToken))
	}
}

func TestRevokingARefreshTokenRevokesTheWholeGrant(t *testing.T) {
	f := newFixture(t)
	clientID := f.registerClient()
	tokens := f.issuedTokens(clientID)

	response := f.postForm("/oauth/revoke", url.Values{"token": {tokens.RefreshToken}})

	if response.StatusCode != http.StatusOK || f.authenticates(tokens.AccessToken) {
		t.Fatalf("status=%d, want 200 and the access token revoked with its grant", response.StatusCode)
	}
	requireFailure(t, f.postForm("/oauth/token", refreshForm(clientID, tokens.RefreshToken)), http.StatusBadRequest, "invalid_grant")
}

func TestRevokingAnUnknownTokenStillSucceeds(t *testing.T) {
	f := newFixture(t)

	if response := f.postForm("/oauth/revoke", url.Values{"token": {"nbo_unknown"}}); response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
}

func TestRevocationRequiresATokenInAFormBody(t *testing.T) {
	f := newFixture(t)

	requireFailure(t, f.postForm("/oauth/revoke", url.Values{}), http.StatusBadRequest, "invalid_request")
	requireFailure(t, f.postJSON("/oauth/revoke", `{"token":"nbo_x"}`), http.StatusBadRequest, "invalid_request")
}

package oauth_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestRegistrationIssuesAPublicClientAndEchoesItsMetadata(t *testing.T) {
	f := newFixture(t)

	response := f.postJSON("/oauth/register", `{"redirect_uris":["`+callbackURL+`"],"client_name":"Claude"}`)

	if response.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %s", response.StatusCode, bodyOf(t, response))
	}
	registered := decodeBody[struct {
		ClientID     string   `json:"client_id"`
		IssuedAt     int64    `json:"client_id_issued_at"`
		Secret       string   `json:"client_secret"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
		RedirectURIs []string `json:"redirect_uris"`
		GrantTypes   []string `json:"grant_types"`
		ClientName   string   `json:"client_name"`
	}](t, response)
	if !strings.HasPrefix(registered.ClientID, "dcr_") || registered.IssuedAt != f.env.Clock.Now().Unix() {
		t.Fatalf("client id %q issued at %d, want a dcr_ id issued now", registered.ClientID, registered.IssuedAt)
	}
	if registered.Secret != "" || registered.AuthMethod != "none" || registered.ClientName != "Claude" || len(registered.RedirectURIs) != 1 || registered.GrantTypes[0] != "authorization_code" {
		t.Fatalf("registered = %+v, want a public client echoing its metadata", registered)
	}
}

func TestRegistrationAcceptsLoopbackHTTPRedirects(t *testing.T) {
	f := newFixture(t)

	response := f.postJSON("/oauth/register", `{"redirect_uris":["http://127.0.0.1:8123/callback","http://localhost/cb"],"client_name":"Claude Code"}`)

	if response.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %s", response.StatusCode, bodyOf(t, response))
	}
}

func TestRegistrationRefusesUnacceptableMetadata(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"http redirect off loopback", `{"redirect_uris":["http://example.com/cb"]}`, "invalid_redirect_uri"},
		{"redirect with a fragment", `{"redirect_uris":["https://example.com/cb#frag"]}`, "invalid_redirect_uri"},
		{"relative redirect", `{"redirect_uris":["/cb"]}`, "invalid_redirect_uri"},
		{"custom scheme redirect", `{"redirect_uris":["claude://cb"]}`, "invalid_redirect_uri"},
		{"no redirects", `{"redirect_uris":[]}`, "invalid_redirect_uri"},
		{"missing redirects", `{"client_name":"x"}`, "invalid_redirect_uri"},
		{"too many redirects", `{"redirect_uris":["https://a.test/1","https://a.test/2","https://a.test/3","https://a.test/4","https://a.test/5","https://a.test/6","https://a.test/7","https://a.test/8","https://a.test/9","https://a.test/10","https://a.test/11"]}`, "invalid_redirect_uri"},
		{"confidential client", `{"redirect_uris":["https://a.test/cb"],"token_endpoint_auth_method":"client_secret_basic"}`, "invalid_client_metadata"},
		{"implicit grant", `{"redirect_uris":["https://a.test/cb"],"grant_types":["implicit"]}`, "invalid_client_metadata"},
		{"token response type", `{"redirect_uris":["https://a.test/cb"],"response_types":["token"]}`, "invalid_client_metadata"},
		{"overlong name", `{"redirect_uris":["https://a.test/cb"],"client_name":"` + strings.Repeat("n", 101) + `"}`, "invalid_client_metadata"},
		{"not json", `redirect_uris=1`, "invalid_client_metadata"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			requireFailure(t, f.postJSON("/oauth/register", tc.body), http.StatusBadRequest, tc.code)
		})
	}
}

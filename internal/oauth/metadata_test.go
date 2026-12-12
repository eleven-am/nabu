package oauth_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func TestMetadataAdvertisesTheAuthorizationServerCapabilities(t *testing.T) {
	f := newFixture(t)

	response := f.get(f.url("/.well-known/oauth-authorization-server"))

	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d content-type=%q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	meta := decodeBody[oauthex.AuthServerMeta](t, response)
	checks := map[string]bool{
		"issuer equals the public url":            meta.Issuer == f.web.URL,
		"authorization endpoint":                  meta.AuthorizationEndpoint == f.web.URL+"/oauth/authorize",
		"token endpoint":                          meta.TokenEndpoint == f.web.URL+"/oauth/token",
		"registration endpoint":                   meta.RegistrationEndpoint == f.web.URL+"/oauth/register",
		"revocation endpoint":                     meta.RevocationEndpoint == f.web.URL+"/oauth/revoke",
		"only the code response type":             slices.Equal(meta.ResponseTypesSupported, []string{"code"}),
		"authorization_code and refresh_token":    slices.Equal(meta.GrantTypesSupported, []string{"authorization_code", "refresh_token"}),
		"only S256 pkce":                          slices.Equal(meta.CodeChallengeMethodsSupported, []string{"S256"}),
		"only public clients at the token":        slices.Equal(meta.TokenEndpointAuthMethodsSupported, []string{"none"}),
		"only public clients at revocation":       slices.Equal(meta.RevocationEndpointAuthMethodsSupported, []string{"none"}),
		"scopes":                                  slices.Equal(meta.ScopesSupported, []string{"read", "read_write"}),
		"client id metadata documents supported":  meta.ClientIDMetadataDocumentSupported,
		"authorization response iss is supported": meta.AuthorizationResponseIssParameterSupported,
	}
	for name, ok := range checks {
		if !ok {
			t.Errorf("metadata does not satisfy: %s (%+v)", name, meta)
		}
	}
}

func TestMetadataAnswersCORSPreflight(t *testing.T) {
	f := newFixture(t)
	request, err := http.NewRequest(http.MethodOptions, f.url("/.well-known/oauth-authorization-server"), nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := f.browser.Do(request)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer closeBody(t, response.Body)

	if response.StatusCode != http.StatusNoContent || response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight status=%d origin=%q", response.StatusCode, response.Header.Get("Access-Control-Allow-Origin"))
	}
}

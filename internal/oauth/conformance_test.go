package oauth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func (f *fixture) mountMCPResource() {
	f.t.Helper()
	metadata := &oauthex.ProtectedResourceMetadata{
		Resource:               f.web.URL + "/mcp",
		AuthorizationServers:   []string{f.web.URL},
		ScopesSupported:        []string{"read", "read_write"},
		BearerMethodsSupported: []string{"header"},
	}
	f.mux.Handle("/.well-known/oauth-protected-resource/mcp", auth.ProtectedResourceMetadataHandler(metadata))
	protect := auth.RequireBearerToken(wallClockVerifier(newVerifier(f)), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: f.web.URL + "/.well-known/oauth-protected-resource/mcp",
	})
	f.mux.Handle("/mcp", protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
}

func (f *fixture) approveInBrowser(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
	authorized, err := f.browser.Get(args.URL)
	if err != nil {
		return nil, err
	}
	defer closeBody(f.t, authorized.Body)
	if authorized.StatusCode != http.StatusFound {
		return nil, fmt.Errorf("authorize status %d", authorized.StatusCode)
	}
	consentURL, err := authorized.Location()
	if err != nil {
		return nil, err
	}
	handle := consentURL.Query().Get("request")
	view := f.consentRequest(handle)
	if view.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("consent request status %d", view.StatusCode)
	}
	f.signIn()
	approved := f.decide(handle, "approve", "read")
	if approved.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("consent status %d", approved.StatusCode)
	}
	callback := redirectOf(f.t, approved)
	query := callback.Query()
	return &auth.AuthorizationResult{Code: query.Get("code"), State: query.Get("state"), Iss: query.Get("iss")}, nil
}

func (f *fixture) authorizeWithSDK(config *auth.AuthorizationCodeHandlerConfig) string {
	f.t.Helper()
	f.mountMCPResource()
	config.RedirectURL = callbackURL
	config.AuthorizationCodeFetcher = f.approveInBrowser
	config.Client = f.web.Client()
	handler, err := auth.NewAuthorizationCodeHandler(config)
	if err != nil {
		f.t.Fatalf("new sdk handler: %v", err)
	}
	unauthenticated := httptest.NewRequest(http.MethodPost, f.web.URL+"/mcp", nil)
	challenge, err := f.web.Client().Do(mustRequest(f.t, f.web.URL+"/mcp"))
	if err != nil {
		f.t.Fatalf("probe mcp: %v", err)
	}
	if challenge.StatusCode != http.StatusUnauthorized {
		f.t.Fatalf("unauthenticated mcp status = %d, want 401", challenge.StatusCode)
	}
	if err := handler.Authorize(f.t.Context(), unauthenticated, challenge); err != nil {
		f.t.Fatalf("sdk authorization flow: %v", err)
	}
	source, err := handler.TokenSource(f.t.Context())
	if err != nil || source == nil {
		f.t.Fatalf("token source = %v, err %v", source, err)
	}
	token, err := source.Token()
	if err != nil {
		f.t.Fatalf("token: %v", err)
	}
	return token.AccessToken
}

func mustRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func (f *fixture) callMCP(accessToken string) int {
	f.t.Helper()
	request := mustRequest(f.t, f.web.URL+"/mcp")
	request.Header.Set("Authorization", "Bearer "+accessToken)
	response, err := f.web.Client().Do(request)
	if err != nil {
		f.t.Fatalf("call mcp: %v", err)
	}
	defer closeBody(f.t, response.Body)
	return response.StatusCode
}

func TestSDKClientCompletesDynamicRegistrationFlowAgainstTheServer(t *testing.T) {
	f := newFixture(t)

	accessToken := f.authorizeWithSDK(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{callbackURL},
			ClientName:              "SDK client",
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
		}},
	})

	if status := f.callMCP(accessToken); status != http.StatusNoContent {
		t.Fatalf("mcp call with the sdk-obtained token = %d, want 204", status)
	}
}

func TestSDKClientCompletesMetadataDocumentFlowAgainstTheServer(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)

	accessToken := f.authorizeWithSDK(&auth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &auth.ClientIDMetadataDocumentConfig{URL: host.clientID()},
	})

	if status := f.callMCP(accessToken); status != http.StatusNoContent {
		t.Fatalf("mcp call with the sdk-obtained token = %d, want 204", status)
	}
	if host.hits.Load() == 0 {
		t.Fatal("the server never fetched the client metadata document")
	}
}

func TestMCPResourceChallengesCallersWithoutAValidToken(t *testing.T) {
	f := newFixture(t)
	f.mountMCPResource()

	if status := f.callMCP("nbo_unknown"); status != http.StatusUnauthorized {
		t.Fatalf("unknown token status = %d, want 401", status)
	}
	if status := f.callMCP(url.QueryEscape("garbage")); status != http.StatusUnauthorized {
		t.Fatalf("garbage token status = %d, want 401", status)
	}
}

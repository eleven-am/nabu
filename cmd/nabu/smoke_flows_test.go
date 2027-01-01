package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/eleven-am/nabu/internal/httpapi"
)

func TestSmokeFirstSignUpBecomesAdminAndInvitesGateTheRest(t *testing.T) {
	s := startSmoke(t)

	adminToken := s.signUp("alice", "")

	if _, failure := s.startSession(httpapi.SignUpPath, s.signUpFields("mallory", "")); failure != "INVITE_REQUIRED" {
		t.Fatalf("second signup without invite failed with %q, want INVITE_REQUIRED", failure)
	}
	var invite struct {
		CreateInvite struct{ Code string } `json:"createInvite"`
	}
	s.mustGraphQL(adminToken, `mutation { createInvite(email: "bob@nabu.test") { code } }`, &invite)
	s.signUp("bob", invite.CreateInvite.Code)
	reused := s.signUpFields("carol", invite.CreateInvite.Code)
	reused["email"] = "bob@nabu.test"
	if _, failure := s.startSession(httpapi.SignUpPath, reused); failure != "INVITE_USED" {
		t.Fatalf("invite reuse failed with %q, want INVITE_USED", failure)
	}
	if token, failure := s.startSession(httpapi.SessionPath, map[string]string{"username": "alice", "password": password}); token == "" {
		t.Fatalf("login failed with %q", failure)
	}
}

func TestSmokeBankConnectionSyncsAccountsAndEvents(t *testing.T) {
	s := startSmoke(t)

	token := s.onboardedUser()

	var data struct {
		Accounts []struct {
			Name string
		}
		TransactionFeed struct {
			Items []struct {
				PayeeName string
				Amount    string
				Direction string
			}
		}
	}
	s.mustGraphQL(token, `query { accounts { name } transactionFeed(take: 5) { items { payeeName amount direction } } }`, &data)
	if len(data.Accounts) != 1 || data.Accounts[0].Name != accountName || len(data.TransactionFeed.Items) != 2 {
		t.Fatalf("accounts = %+v, events = %+v, want the one fixture account with its two events", data.Accounts, data.TransactionFeed.Items)
	}
	if reply := s.graphQL(token, `mutation { requestSync { id } }`); reply.failure() != "SYNC_COOLDOWN" {
		t.Fatalf("immediate second sync failed with %q, want SYNC_COOLDOWN", reply.failure())
	}
}

func TestSmokeMCPOverAPIKeyHonoursScopeAndRevocation(t *testing.T) {
	s := startSmoke(t)
	token := s.onboardedUser()
	key, keyID := s.createAPIKey(token, "read")
	session, err := s.apiKeySession(key)
	if err != nil {
		t.Fatalf("connect with api key: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) == 0 {
		t.Fatalf("tools/list = %v, %v", tools, err)
	}
	accounts, err := s.callTool(session, "list_accounts")
	if err != nil || accounts.IsError || !strings.Contains(toolText(t, accounts), accountDisplay) {
		t.Fatalf("list_accounts = %v, %v, want the fixture account", accounts, err)
	}
	denied, err := s.callTool(session, "request_sync")
	if err != nil || !denied.IsError || !strings.Contains(toolText(t, denied), "read scope") {
		t.Fatalf("request_sync with a read key = %v, %v, want the scope tool error", denied, err)
	}

	var revoked struct{}
	s.mustGraphQL(token, fmt.Sprintf(`mutation { revokeApiKey(id: %q) { id } }`, keyID), &revoked)

	response, _ := s.request(http.MethodPost, "/mcp", "Bearer "+key, strings.NewReader("{}"), "application/json")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked key status = %d, want 401", response.StatusCode)
	}
	if _, err := s.callTool(session, "list_accounts"); err == nil {
		t.Fatal("the connected client kept working after its key was revoked")
	}
}

func (s *smoke) approveConsent(scope string) func(context.Context, *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
	return func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		handle, err := s.consentHandleFor(args.URL)
		if err != nil {
			return nil, err
		}
		session, err := s.browserSession("alice")
		if err != nil {
			return nil, err
		}
		callback, err := s.decideConsent(session, map[string]string{"request": handle, "decision": "approve", "scope": scope})
		if err != nil {
			return nil, err
		}
		query := callback.Query()
		return &auth.AuthorizationResult{Code: query.Get("code"), State: query.Get("state"), Iss: query.Get("iss")}, nil
	}
}

func (s *smoke) consentHandleFor(authorizeURL string) (string, error) {
	authorize, err := s.http().Get(authorizeURL)
	if err != nil {
		return "", err
	}
	closeBody(s.t, authorize.Body)
	consentURL, err := authorize.Location()
	if err != nil || authorize.StatusCode != http.StatusFound {
		return "", fmt.Errorf("authorize status %d: %v", authorize.StatusCode, err)
	}
	return consentURL.Query().Get("request"), nil
}

func (s *smoke) browserSession(username string) (*http.Cookie, error) {
	response, err := s.ownOriginJSON(http.MethodPost, "/v1/session", nil, map[string]string{"username": username, "password": password})
	if err != nil {
		return nil, err
	}
	closeBody(s.t, response.Body)
	for _, cookie := range response.Cookies() {
		if cookie.Value != "" {
			return cookie, nil
		}
	}
	return nil, fmt.Errorf("sign-in status %d set no session cookie", response.StatusCode)
}

func (s *smoke) decideConsent(session *http.Cookie, decision map[string]string) (*url.URL, error) {
	response, err := s.ownOriginJSON(http.MethodPost, "/oauth/consent", session, decision)
	if err != nil {
		return nil, err
	}
	defer closeBody(s.t, response.Body)
	var outcome struct {
		Redirect string `json:"redirect"`
	}
	if err := json.NewDecoder(response.Body).Decode(&outcome); err != nil || response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("consent status %d: %v", response.StatusCode, err)
	}
	return url.Parse(outcome.Redirect)
}

func (s *smoke) ownOriginJSON(method, path string, session *http.Cookie, body any) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(method, s.env.PublicURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", s.env.PublicURL)
	if session != nil {
		request.AddCookie(session)
	}
	return s.http().Do(request)
}

func (s *smoke) oauthSession(scope string) (*mcp.ClientSession, auth.OAuthHandler) {
	s.t.Helper()
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{oauthRedirect},
			ClientName:              "Smoke client",
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
		}},
		RedirectURL:              oauthRedirect,
		AuthorizationCodeFetcher: s.approveConsent(scope),
		Client:                   s.http(),
	})
	if err != nil {
		s.t.Fatalf("create oauth handler: %v", err)
	}
	session, err := s.mcpSession(&mcp.StreamableClientTransport{HTTPClient: s.http(), OAuthHandler: handler})
	if err != nil {
		s.t.Fatalf("connect through the oauth flow: %v\n%s", err, s.logs.String())
	}
	s.t.Cleanup(func() { _ = session.Close() })
	return session, handler
}

func TestSmokeMCPOverOAuthFlowServesReadWriteGrantUntilRevoked(t *testing.T) {
	s := startSmoke(t)
	token := s.onboardedUser()
	session, handler := s.oauthSession("read_write")

	accounts, err := s.callTool(session, "list_accounts")
	if err != nil || accounts.IsError || !strings.Contains(toolText(t, accounts), accountDisplay) {
		t.Fatalf("list_accounts over oauth = %v, %v, want the fixture account", accounts, err)
	}
	cooldown, err := s.callTool(session, "request_sync")
	if err != nil || !cooldown.IsError || strings.Contains(toolText(t, cooldown), "read scope") {
		t.Fatalf("request_sync with a read_write grant = %v, %v, want the cooldown refusal and not a scope refusal", cooldown, err)
	}
	oauthToken := s.accessTokenOf(handler)
	response, _ := s.request(http.MethodPost, "/graphql", "Bearer "+oauthToken, strings.NewReader(`{"query":"query { __typename }"}`), "application/json")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("oauth token on /graphql status = %d, want 401", response.StatusCode)
	}

	var grants struct {
		OauthGrants []struct{ ID string } `json:"oauthGrants"`
	}
	s.mustGraphQL(token, `query { oauthGrants { id } }`, &grants)
	if len(grants.OauthGrants) != 1 {
		t.Fatalf("grants = %+v, want the one grant the flow created", grants.OauthGrants)
	}
	var revoked struct{}
	s.mustGraphQL(token, fmt.Sprintf(`mutation { revokeOAuthGrant(id: %q) { id } }`, grants.OauthGrants[0].ID), &revoked)
	response, _ = s.request(http.MethodPost, "/mcp", "Bearer "+oauthToken, strings.NewReader("{}"), "application/json")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked grant status = %d, want 401", response.StatusCode)
	}
}

func TestSmokeMCPOverOAuthFlowRefusesWritesToAReadGrant(t *testing.T) {
	s := startSmoke(t)
	s.onboardedUser()
	session, _ := s.oauthSession("read")

	denied, err := s.callTool(session, "request_sync")

	if err != nil || !denied.IsError || !strings.Contains(toolText(t, denied), "read scope") {
		t.Fatalf("request_sync with a read grant = %v, %v, want the scope tool error", denied, err)
	}
}

func (s *smoke) accessTokenOf(handler auth.OAuthHandler) string {
	s.t.Helper()
	source, err := handler.TokenSource(s.t.Context())
	if err != nil || source == nil {
		s.t.Fatalf("oauth token source = %v, %v", source, err)
	}
	token, err := source.Token()
	if err != nil {
		s.t.Fatalf("oauth token: %v", err)
	}
	return token.AccessToken
}

func TestSmokeUnauthenticatedMCPIsChallengedAndDiscoveryDocumentsAreServed(t *testing.T) {
	s := startSmoke(t)

	response, _ := s.request(http.MethodPost, "/mcp", "", strings.NewReader("{}"), "application/json")

	want := `resource_metadata="` + s.env.PublicURL + `/.well-known/oauth-protected-resource/mcp"`
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), want) {
		t.Fatalf("status %d WWW-Authenticate %q, want 401 carrying %s", response.StatusCode, response.Header.Get("WWW-Authenticate"), want)
	}
	for path, field := range map[string]string{
		"/.well-known/oauth-protected-resource/mcp": `"resource":"` + s.env.PublicURL + `/mcp"`,
		"/.well-known/oauth-authorization-server":   `"issuer":"` + s.env.PublicURL + `"`,
	} {
		document, body := s.request(http.MethodGet, path, "", nil, "")
		if document.StatusCode != http.StatusOK || !strings.Contains(body, field) {
			t.Fatalf("%s: status %d body %s, want it to contain %s", path, document.StatusCode, body, field)
		}
	}
}

func TestSmokeServerStopsCleanlyWhenTheContextEnds(t *testing.T) {
	s := startSmoke(t)

	s.stop()

	select {
	case err := <-s.stopped:
		if err != nil {
			t.Fatalf("run returned %v after shutdown, want nil", err)
		}
	case <-time.After(shutdownTimeout):
		t.Fatal("run did not return after the context ended")
	}
}

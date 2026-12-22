package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/eleven-am/nabu/internal/bootstrap"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store/gqlhandshake"
)

const (
	bankAppID       = "smoke-app"
	bankCode        = "smoke-bank-code"
	accountUID      = "smoke-account-1"
	accountName     = "Smoke current account"
	accountDisplay  = "Boursorama"
	password        = "correct horse battery"
	oauthRedirect   = "https://claude.ai/api/mcp/auth_callback"
	startupTimeout  = 30 * time.Second * slowdownFactor
	settleTimeout   = 30 * time.Second
	shutdownTimeout = 15 * time.Second
)

func TestMain(m *testing.M) {
	os.Exit(servertest.Run(m))
}

type smoke struct {
	t       *testing.T
	env     *servertest.Environment
	bank    *ebfake.Server
	keyPEM  string
	logs    *servertest.LogBuffer
	stop    context.CancelFunc
	stopped chan error

	incarnation string
}

func startSmoke(t *testing.T) *smoke {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate bank key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal bank key: %v", err)
	}
	bank := ebfake.New(t, bankAppID, &key.PublicKey)
	s := &smoke{
		t:       t,
		env:     servertest.NewEnvironment(t, bank.Config().BaseURL),
		bank:    bank,
		keyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		logs:    &servertest.LogBuffer{},
		stopped: make(chan error, 1),
	}
	s.stageBankFixtures()
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	go func() {
		s.stopped <- bootstrap.Run(ctx, bootstrap.Options{Lookup: s.env.Lookup, Logs: s.logs, Bundle: servertest.Bundle(), Listener: s.env.Listener()})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-s.stopped:
		case <-time.After(shutdownTimeout):
		}
	})
	s.waitHealthy()
	return s
}

func (s *smoke) stageBankFixtures() {
	booked := time.Now().AddDate(0, 0, -3).Format(time.DateOnly)
	s.bank.AddSession(bankCode, enablebanking.SessionResponse{
		SessionID: "smoke-session",
		ASPSP:     enablebanking.ASPSP{Name: "Boursorama", Country: "FR"},
		Access:    enablebanking.SessionAccess{ValidUntil: time.Now().AddDate(0, 3, 0)},
		Accounts: []enablebanking.AccountResponse{{
			UID:             accountUID,
			AccountID:       enablebanking.AccountIdentifier{IBAN: "FR7630006000011234567890189"},
			Name:            accountName,
			Currency:        "EUR",
			CashAccountType: "CACC",
		}},
	})
	s.bank.SetTransactions(accountUID, ebfake.TransactionPage{Transactions: []enablebanking.TransactionEntry{
		smokeEntry("smoke-tx-1", booked, "12.99", "DBIT", "Netflix"),
		smokeEntry("smoke-tx-2", booked, "45.00", "DBIT", "Groceries"),
	}})
	s.bank.SetBalances(accountUID, enablebanking.BalanceEntry{
		BalanceType:   "CLBD",
		BalanceAmount: enablebanking.Amount{Amount: "1000.00", Currency: "EUR"},
	})
}

func smokeEntry(id, booked, amount, indicator, creditor string) enablebanking.TransactionEntry {
	return enablebanking.TransactionEntry{
		TransactionID:        id,
		BookingDate:          booked,
		TransactionAmount:    enablebanking.Amount{Amount: amount, Currency: "EUR"},
		CreditDebitIndicator: indicator,
		Creditor:             &enablebanking.Party{Name: creditor},
	}
}

func (s *smoke) waitHealthy() {
	s.t.Helper()
	deadline := time.Now().Add(startupTimeout)
	for {
		response, err := s.http().Get(s.env.PublicURL + "/healthz")
		if err == nil {
			status := response.StatusCode
			closeBody(s.t, response.Body)
			if status == http.StatusOK {
				return
			}
		}
		select {
		case err := <-s.stopped:
			s.t.Fatalf("server exited before becoming healthy: %v\n%s", err, s.logs.String())
		default:
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("server never became healthy (last error %v)\n%s", err, s.logs.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (s *smoke) http() *http.Client {
	return &http.Client{
		Timeout:       startupTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func closeBody(t *testing.T, body io.Closer) {
	t.Helper()
	if err := body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}
}

func (s *smoke) request(method, path, authorization string, body io.Reader, contentType string, edits ...func(*http.Request)) (*http.Response, string) {
	s.t.Helper()
	request, err := http.NewRequestWithContext(s.t.Context(), method, s.env.PublicURL+path, body)
	if err != nil {
		s.t.Fatalf("build %s %s: %v", method, path, err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	for _, edit := range edits {
		edit(request)
	}
	response, err := s.http().Do(request)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer closeBody(s.t, response.Body)
	content, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatalf("read %s %s: %v", method, path, err)
	}
	return response, string(content)
}

type graphQLReply struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message    string `json:"message"`
		Extensions struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		} `json:"extensions"`
	} `json:"errors"`
}

func (r graphQLReply) failure() string {
	if len(r.Errors) == 0 {
		return ""
	}
	if reason := r.Errors[0].Extensions.Reason; reason != "" {
		return reason
	}
	return r.Errors[0].Extensions.Code
}

func (s *smoke) graphQL(token, query string) graphQLReply {
	s.t.Helper()
	return s.graphQLWith(token, query, nil)
}

func (s *smoke) requestWaitingForRateLimit(method, path, authorization string, payload []byte, edits ...func(*http.Request)) (*http.Response, string) {
	s.t.Helper()
	response, body := s.request(method, path, authorization, bytes.NewReader(payload), "application/json", edits...)
	if response.StatusCode != http.StatusTooManyRequests {
		return response, body
	}
	wait, err := strconv.Atoi(response.Header.Get("Retry-After"))
	if err != nil {
		s.t.Fatalf("rate limited without a usable Retry-After: %v", err)
	}
	time.Sleep(time.Duration(wait) * time.Second)
	return s.request(method, path, authorization, bytes.NewReader(payload), "application/json", edits...)
}

func (s *smoke) dataIncarnation(authorization string) string {
	s.t.Helper()
	if s.incarnation == "" {
		found, err := gqlhandshake.Discover(func(body []byte) ([]byte, error) {
			response, content := s.request(http.MethodPost, "/graphql", authorization, bytes.NewReader(body), "application/json")
			if response.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("discovery status %d: %s", response.StatusCode, content)
			}
			return []byte(content), nil
		})
		if err != nil {
			s.t.Fatalf("discover data incarnation: %v", err)
		}
		s.incarnation = found
	}
	return s.incarnation
}

func (s *smoke) graphQLWith(token, query string, variables map[string]any) graphQLReply {
	s.t.Helper()
	authorization := ""
	if token != "" {
		authorization = "Bearer " + token
	}
	payload, err := gqlhandshake.Body(s.dataIncarnation(authorization), query, variables)
	if err != nil {
		s.t.Fatalf("encode query: %v", err)
	}
	response, body := s.requestWaitingForRateLimit(http.MethodPost, "/graphql", authorization, payload)
	if response.StatusCode != http.StatusOK {
		s.t.Fatalf("graphql status %d: %s", response.StatusCode, body)
	}
	var reply graphQLReply
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		s.t.Fatalf("decode graphql reply %q: %v", body, err)
	}
	return reply
}

func (s *smoke) mustGraphQL(token, query string, into any) {
	s.t.Helper()
	s.mustGraphQLWith(token, query, nil, into)
}

func (s *smoke) mustGraphQLWith(token, query string, variables map[string]any, into any) {
	s.t.Helper()
	reply := s.graphQLWith(token, query, variables)
	if len(reply.Errors) > 0 {
		s.t.Fatalf("graphql %q failed: %+v\nserver log:\n%s", query, reply.Errors, s.logs.String())
	}
	if err := json.Unmarshal(reply.Data, into); err != nil {
		s.t.Fatalf("decode data %s: %v", reply.Data, err)
	}
}

func (s *smoke) startSession(path string, fields map[string]string) (string, string) {
	s.t.Helper()
	payload, err := json.Marshal(fields)
	if err != nil {
		s.t.Fatalf("encode %s: %v", path, err)
	}
	response, body := s.requestWaitingForRateLimit(http.MethodPost, path, "", payload, func(request *http.Request) {
		request.Header.Set("Origin", s.env.PublicURL)
	})
	if response.StatusCode != http.StatusNoContent {
		var failure struct{ Code, Reason string }
		if err = json.Unmarshal([]byte(body), &failure); err != nil {
			s.t.Fatalf("%s answered %d: %s", path, response.StatusCode, body)
		}
		return "", cmp.Or(failure.Reason, failure.Code)
	}
	cookies := response.Cookies()
	if len(cookies) != 1 {
		s.t.Fatalf("%s set %d cookies", path, len(cookies))
	}
	return cookies[0].Value, ""
}

func (s *smoke) signUpFields(username, inviteCode string) map[string]string {
	return map[string]string{"email": username + "@nabu.test", "username": username, "password": password, "inviteCode": inviteCode}
}

func (s *smoke) signUp(username, inviteCode string) string {
	s.t.Helper()
	token, failure := s.startSession(httpapi.SignUpPath, s.signUpFields(username, inviteCode))
	if failure != "" {
		s.t.Fatalf("sign up %s failed with %q\nserver log:\n%s", username, failure, s.logs.String())
	}
	return token
}

func (s *smoke) connectBank(token, username string) {
	s.t.Helper()
	var credentials struct{}
	s.mustGraphQLWith(token,
		`mutation ($appId: String!, $key: String!) { setBankingCredentials(appId: $appId, privateKeyPem: $key) { id } }`,
		map[string]any{"appId": bankAppID, "key": s.keyPEM}, &credentials)
	var started struct {
		StartBankConnection struct{ AuthorizationURL string } `json:"startBankConnection"`
	}
	s.mustGraphQL(token, `mutation { startBankConnection(aspspName: "Boursorama", country: "FR") { authorizationUrl } }`, &started)
	if started.StartBankConnection.AuthorizationURL == "" {
		s.t.Fatal("startBankConnection returned no authorization url")
	}
	requests := s.bank.Requests(ebfake.StartAuth)
	var authorization struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(requests[len(requests)-1].Body, &authorization); err != nil || authorization.State == "" {
		s.t.Fatalf("read the connection state sent to the bank: %v", err)
	}
	callback := url.Values{"state": {authorization.State}, "code": {bankCode}}
	returned, _ := s.request(http.MethodGet, "/v1/auth/callback?"+callback.Encode(), "", nil, "")
	if location := returned.Header.Get("Location"); returned.StatusCode != http.StatusSeeOther || location != "/bank-callback?"+callback.Encode() {
		s.t.Fatalf("bank redirect status %d location %q, want the app page that finishes the connection", returned.StatusCode, location)
	}
	session, err := s.browserSession(username)
	if err != nil {
		s.t.Fatalf("sign in to finish the connection: %v", err)
	}
	finished, err := s.ownOriginJSON(http.MethodPost, "/v1/auth/callback", session, map[string]string{"state": authorization.State, "code": bankCode})
	if err != nil {
		s.t.Fatalf("finish the connection: %v", err)
	}
	closeBody(s.t, finished.Body)
	if finished.StatusCode != http.StatusNoContent {
		s.t.Fatalf("finish status %d\n%s", finished.StatusCode, s.logs.String())
	}
}

func (s *smoke) waitForSucceededSync(token string) {
	s.t.Helper()
	deadline := time.Now().Add(settleTimeout)
	for {
		var data struct {
			SyncRuns []struct{ Status string } `json:"syncRuns"`
		}
		s.mustGraphQL(token, `query { syncRuns { status } }`, &data)
		if len(data.SyncRuns) > 0 && data.SyncRuns[0].Status == "succeeded" {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("no sync run succeeded in time: %+v\n%s", data.SyncRuns, s.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *smoke) onboardedUser() string {
	s.t.Helper()
	token := s.signUp("alice", "")
	s.connectBank(token, "alice")
	s.waitForSucceededSync(token)
	return token
}

func (s *smoke) createAPIKey(token, scope string) (key, id string) {
	s.t.Helper()
	var data struct {
		CreateApiKey struct {
			Key    string
			ApiKey struct{ ID string } `json:"apiKey"`
		} `json:"createApiKey"`
	}
	s.mustGraphQL(token, fmt.Sprintf(`mutation { createApiKey(name: "smoke", scope: %s) { key apiKey { id } } }`, scope), &data)
	return data.CreateApiKey.Key, data.CreateApiKey.ApiKey.ID
}

type headerTransport struct {
	authorization string
	next          http.RoundTripper
}

func (h headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	cloned := request.Clone(request.Context())
	cloned.Header.Set("Authorization", h.authorization)
	return h.next.RoundTrip(cloned)
}

func (s *smoke) mcpSession(transport *mcp.StreamableClientTransport) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "1"}, nil)
	transport.Endpoint = s.env.PublicURL + "/mcp"
	transport.DisableStandaloneSSE = true
	transport.MaxRetries = -1
	return client.Connect(s.t.Context(), transport, nil)
}

func (s *smoke) apiKeySession(key string) (*mcp.ClientSession, error) {
	httpClient := &http.Client{Transport: headerTransport{authorization: "Bearer " + key, next: http.DefaultTransport}}
	return s.mcpSession(&mcp.StreamableClientTransport{HTTPClient: httpClient})
}

func (s *smoke) callTool(session *mcp.ClientSession, name string) (*mcp.CallToolResult, error) {
	return session.CallTool(s.t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
}

func toolText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encode tool result: %v", err)
	}
	return string(encoded)
}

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

package oauth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	callbackURL = "https://claude.ai/api/mcp/auth_callback"
	verifier    = "0123456789012345678901234567890123456789012"
)

func TestMain(m *testing.M) {
	os.Exit(storetest.Run(m))
}

type fixture struct {
	t       *testing.T
	env     *storetest.Env
	web     *httptest.Server
	mux     *http.ServeMux
	browser *http.Client
	user    storetest.TestUser
	oauth   *oauth.Server
	signed  bool
}

func newFixture(t *testing.T, options ...func(*oauth.Config)) *fixture {
	t.Helper()
	env := storetest.New(t)
	mux := http.NewServeMux()
	web := httptest.NewUnstartedServer(mux)
	web.StartTLS()
	t.Cleanup(web.Close)
	env.Deps.Endpoints = config.NewEndpoints(web.URL)
	serverConfig := oauth.Config{
		App:             env.App,
		Deps:            env.Deps,
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		MetadataFetcher: web.Client().Transport,
	}
	for _, option := range options {
		option(&serverConfig)
	}
	server, err := oauth.New(serverConfig)
	if err != nil {
		t.Fatalf("new oauth server: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	graphql, err := env.App.GraphQL(httpapi.GraphQLConfig(log))
	if err != nil {
		t.Fatalf("build graphql: %v", err)
	}
	mux.Handle("/", httpapi.New(httpapi.Config{
		Logger:      log,
		App:         env.App,
		System:      env.System,
		Deps:        env.Deps,
		GraphQL:     graphql.Handler(),
		MCP:         http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		MCPVerifier: oauth.NewVerifier(env.System, env.Deps, log),
		OAuth:       server.Routes(),
		Healthy:     func() bool { return true },
	}))
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	browser := &http.Client{
		Transport:     web.Client().Transport,
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &fixture{t: t, env: env, web: web, mux: mux, browser: browser, user: env.AddUser(t, "alice", store.RoleMember), oauth: server}
}

func (f *fixture) url(path string) string {
	return f.web.URL + path
}

func (f *fixture) get(target string) *http.Response {
	f.t.Helper()
	response, err := f.browser.Get(target)
	if err != nil {
		f.t.Fatalf("GET %s: %v", target, err)
	}
	f.t.Cleanup(func() { closeBody(f.t, response.Body) })
	return response
}

func (f *fixture) postForm(path string, values url.Values) *http.Response {
	f.t.Helper()
	response, err := f.browser.PostForm(f.url(path), values)
	if err != nil {
		f.t.Fatalf("POST %s: %v", path, err)
	}
	f.t.Cleanup(func() { closeBody(f.t, response.Body) })
	return response
}

func (f *fixture) postJSON(path, body string) *http.Response {
	f.t.Helper()
	response, err := f.browser.Post(f.url(path), "application/json", strings.NewReader(body))
	if err != nil {
		f.t.Fatalf("POST %s: %v", path, err)
	}
	f.t.Cleanup(func() { closeBody(f.t, response.Body) })
	return response
}

func (f *fixture) sendJSON(method, path, body string, headers map[string]string) *http.Response {
	f.t.Helper()
	request, err := http.NewRequest(method, f.url(path), strings.NewReader(body))
	if err != nil {
		f.t.Fatalf("build %s %s: %v", method, path, err)
	}
	request.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := f.browser.Do(request)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	f.t.Cleanup(func() { closeBody(f.t, response.Body) })
	return response
}

func (f *fixture) ownOrigin() map[string]string {
	return map[string]string{"Origin": f.web.URL}
}

func (f *fixture) signIn() {
	f.t.Helper()
	if f.signed {
		return
	}
	body, err := json.Marshal(map[string]string{"username": f.user.Username, "password": storetest.Password})
	if err != nil {
		f.t.Fatal(err)
	}
	if response := f.sendJSON(http.MethodPost, "/v1/session", string(body), f.ownOrigin()); response.StatusCode != http.StatusNoContent {
		f.t.Fatalf("sign in status = %d: %s", response.StatusCode, bodyOf(f.t, response))
	}
	f.signed = true
}

func bodyOf(t *testing.T, response *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

func decodeBody[T any](t *testing.T, response *http.Response) T {
	t.Helper()
	var decoded T
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return decoded
}

type oauthFailure struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

func requireFailure(t *testing.T, response *http.Response, status int, code string) {
	t.Helper()
	if response.StatusCode != status {
		t.Fatalf("status = %d, want %d (body %q)", response.StatusCode, status, bodyOf(t, response))
	}
	failure := decodeBody[oauthFailure](t, response)
	if failure.Error != code || failure.Description == "" {
		t.Fatalf("failure = %+v, want error %q with a description", failure, code)
	}
}

func (f *fixture) registerClient() string {
	f.t.Helper()
	response := f.postJSON("/oauth/register", `{"redirect_uris":["`+callbackURL+`"],"client_name":"Claude","token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"],"response_types":["code"]}`)
	if response.StatusCode != http.StatusCreated {
		f.t.Fatalf("register status = %d: %s", response.StatusCode, bodyOf(f.t, response))
	}
	registered := decodeBody[struct {
		ClientID string `json:"client_id"`
	}](f.t, response)
	return registered.ClientID
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (f *fixture) authorizeValues(clientID string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {callbackURL},
		"state":                 {"state-xyz"},
		"code_challenge":        {challengeOf(verifier)},
		"code_challenge_method": {"S256"},
		"scope":                 {"read_write"},
		"resource":              {f.web.URL + "/mcp"},
	}
}

func (f *fixture) authorize(values url.Values) *http.Response {
	return f.get(f.url("/oauth/authorize") + "?" + values.Encode())
}

func locationOf(t *testing.T, response *http.Response) *url.URL {
	t.Helper()
	location, err := response.Location()
	if err != nil {
		t.Fatalf("response has no location (status %d): %v", response.StatusCode, err)
	}
	return location
}

type consentRequestReply struct {
	Client struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		Host string `json:"host"`
	} `json:"client"`
	RedirectHost   string `json:"redirectHost"`
	RequestedScope string `json:"requestedScope"`
	ExpiresAt      string `json:"expiresAt"`
}

func (f *fixture) consentRequest(handle string) *http.Response {
	return f.get(f.url("/oauth/consent/request") + "?request=" + url.QueryEscape(handle))
}

func (f *fixture) startConsent(clientID string) string {
	f.t.Helper()
	response := f.authorize(f.authorizeValues(clientID))
	if response.StatusCode != http.StatusFound {
		f.t.Fatalf("authorize status = %d: %s", response.StatusCode, bodyOf(f.t, response))
	}
	location := locationOf(f.t, response)
	if location.Path != "/consent" {
		f.t.Fatalf("authorize redirected to %s, want the /consent route", location)
	}
	handle := location.Query().Get("request")
	view := f.consentRequest(handle)
	if view.StatusCode != http.StatusOK {
		f.t.Fatalf("consent request status = %d: %s", view.StatusCode, bodyOf(f.t, view))
	}
	return handle
}

func (f *fixture) decide(handle, decision, scope string) *http.Response {
	f.t.Helper()
	return f.decideWith(handle, decision, scope, f.ownOrigin())
}

func (f *fixture) decideWith(handle, decision, scope string, headers map[string]string) *http.Response {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"request": handle, "decision": decision, "scope": scope})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.sendJSON(http.MethodPost, "/oauth/consent", string(body), headers)
}

func redirectOf(t *testing.T, response *http.Response) *url.URL {
	t.Helper()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("decision status = %d: %s", response.StatusCode, bodyOf(t, response))
	}
	reply := decodeBody[struct {
		Redirect string `json:"redirect"`
	}](t, response)
	target, err := url.Parse(reply.Redirect)
	if err != nil || target.Host == "" {
		t.Fatalf("decision redirect %q is not a url: %v", reply.Redirect, err)
	}
	return target
}

type consentFailureReply struct {
	Reason string `json:"reason"`
}

func requireConsentFailure(t *testing.T, response *http.Response, status int, reason string) {
	t.Helper()
	if response.StatusCode != status {
		t.Fatalf("status = %d, want %d (body %q)", response.StatusCode, status, bodyOf(t, response))
	}
	if got := decodeBody[consentFailureReply](t, response).Reason; got != reason {
		t.Fatalf("reason = %q, want %q", got, reason)
	}
}

func (f *fixture) consentFormBody(handle string) string {
	return url.Values{"request": {handle}, "decision": {"approve"}, "scope": {"read"}}.Encode()
}

func (f *fixture) approvedCode(clientID string) string {
	f.t.Helper()
	f.signIn()
	handle := f.startConsent(clientID)
	return redirectOf(f.t, f.decide(handle, "approve", "read_write")).Query().Get("code")
}

func (f *fixture) codeExchangeForm(clientID, code string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {clientID},
		"redirect_uri":  {callbackURL},
		"code_verifier": {verifier},
		"resource":      {f.web.URL + "/mcp"},
	}
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func (f *fixture) issuedTokens(clientID string) tokenReply {
	f.t.Helper()
	response := f.postForm("/oauth/token", f.codeExchangeForm(clientID, f.approvedCode(clientID)))
	if response.StatusCode != http.StatusOK {
		f.t.Fatalf("token status = %d: %s", response.StatusCode, bodyOf(f.t, response))
	}
	return decodeBody[tokenReply](f.t, response)
}

func (f *fixture) authenticates(rawToken string) bool {
	f.t.Helper()
	_, _, err := store.AuthenticateBearer(f.t.Context(), f.env.System, f.env.Deps, rawToken)
	return err == nil
}

func closeBody(t *testing.T, body io.Closer) {
	t.Helper()
	if err := body.Close(); err != nil {
		t.Errorf("close body: %v", err)
	}
}

package httpapi_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

func TestHealthReportsWorkerState(t *testing.T) {
	f := newFixture(t)

	if response := f.get("/healthz"); response.Code != http.StatusOK {
		t.Fatalf("healthy status = %d, want 200", response.Code)
	}
	f.healthy = false
	if response := f.get("/healthz"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy status = %d, want 503", response.Code)
	}
}

func TestMCPRouteChallengesWithProtectedResourceMetadata(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cases := map[string]string{
		"no credential":   "",
		"jwt":             bearer(f.jwtFor(alice)),
		"unknown api key": bearer("nbu_unknown"),
		"unknown oauth":   bearer("nbo_unknown"),
	}

	for name, authorization := range cases {
		t.Run(name, func(t *testing.T) {
			response := f.do(t.Context(), http.MethodPost, "/mcp", authorization, "{}")

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", response.Code)
			}
			if challenge := response.Header().Get("WWW-Authenticate"); !strings.Contains(challenge, resourceMetadataChallenge()) {
				t.Fatalf("WWW-Authenticate = %q, want it to carry %s", challenge, resourceMetadataChallenge())
			}
		})
	}
}

func TestMCPRouteAdmitsValidAPIKeyAndRefusesRevokedOne(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, keyID := f.apiKeyFor(alice, store.ScopeRead)

	if response := f.do(t.Context(), http.MethodPost, "/mcp", bearer(key), "{}"); response.Code != http.StatusNoContent {
		t.Fatalf("valid key status = %d, want the handler's 204", response.Code)
	}
	if _, err := store.Mutate(t.Context(), f.env.Caller(t, alice, store.ScopeReadWrite), store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID}); err != nil {
		t.Fatalf("revoke api key: %v", err)
	}
	if response := f.do(t.Context(), http.MethodPost, "/mcp", bearer(key), "{}"); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key status = %d, want 401", response.Code)
	}
}

func TestProtectedResourceMetadataNamesTheMCPResourceAndIssuer(t *testing.T) {
	f := newFixture(t)

	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		response := f.get(path)

		body := bodyOf(t, response)
		for _, want := range []string{`"resource":"` + publicURL + `/mcp"`, `"authorization_servers":["` + publicURL + `"]`} {
			if response.Code != http.StatusOK || !strings.Contains(body, want) {
				t.Fatalf("%s: status %d body %s, want it to contain %s", path, response.Code, body, want)
			}
		}
	}
}

func TestAnonymousRequestsAreRateLimited(t *testing.T) {
	f := newFixture(t)
	const burst = 10
	for range burst {
		if response := f.graphQL("", `query { __typename }`); response.Code == http.StatusTooManyRequests {
			t.Fatal("an anonymous request inside the burst was throttled")
		}
	}

	response := f.graphQL("", `query { __typename }`)

	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d Retry-After %q, want 429 with a retry hint", response.Code, response.Header().Get("Retry-After"))
	}
}

func TestAuthenticatedRequestsAreNotChargedToTheAnonymousLimiter(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	authorization := bearer(f.jwtFor(alice))
	for range 20 {
		f.graphQL("", `query { __typename }`)
	}

	response := f.graphQL(authorization, viewerQuery)

	if response.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d, want 200 while anonymous callers are throttled", response.Code)
	}
}

const oauthRequestsPerConnection = 3

func newOAuthFixture(t *testing.T, reached *atomic.Int32) *fixture {
	t.Helper()
	counting := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	return newFixture(t, func(config *httpapi.Config) {
		config.OAuth = []httpapi.Route{
			{Pattern: "POST /oauth/throttled", Handler: counting, Bucket: httpapi.BucketOAuth},
			{Pattern: "POST /oauth/password", Handler: counting, Bucket: httpapi.BucketLogin},
			{Pattern: "POST /oauth/open", Handler: counting},
		}
	})
}

func (f *fixture) sendOAuthRequests() int {
	f.t.Helper()
	for range oauthRequestsPerConnection {
		if response := f.do(f.t.Context(), http.MethodPost, "/oauth/throttled", "", ""); response.Code != http.StatusNoContent {
			return response.Code
		}
	}
	return http.StatusNoContent
}

func (f *fixture) connectOAuthClient() int {
	f.t.Helper()
	if status := f.sendOAuthRequests(); status != http.StatusNoContent {
		return status
	}
	return f.do(f.t.Context(), http.MethodPost, "/oauth/password", "", "").Code
}

func TestBackToBackOAuthConnectionsAreNotThrottled(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)

	for connection := 1; connection <= 3; connection++ {
		if status := f.connectOAuthClient(); status != http.StatusNoContent {
			t.Fatalf("connection %d got status %d, want every request admitted", connection, status)
		}
	}
}

func TestOAuthFloodIsThrottledWithoutDrainingTheLoginLimiter(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	var throttled bool
	for range 100 {
		if f.do(t.Context(), http.MethodPost, "/oauth/throttled", "", "").Code == http.StatusTooManyRequests {
			throttled = true
		}
	}

	login := f.graphQL("", `query { __typename }`)

	if !throttled {
		t.Fatal("a flood of oauth requests was never throttled")
	}
	if login.Code == http.StatusTooManyRequests {
		t.Fatal("oauth traffic drained the anonymous login limiter")
	}
}

func TestLoginFloodDoesNotThrottleOAuthConnections(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	for range 20 {
		f.graphQL("", `query { __typename }`)
	}

	if status := f.sendOAuthRequests(); status != http.StatusNoContent {
		t.Fatalf("oauth requests got status %d while logins were throttled, want 204", status)
	}
}

func TestPasswordPostsDrainTheLoginBucket(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	for range 20 {
		f.do(t.Context(), http.MethodPost, "/oauth/password", "", "")
	}

	login := f.graphQL("", `query { __typename }`)
	if login.Code != http.StatusTooManyRequests {
		t.Fatalf("login status = %d after password posts drained the bucket, want 429", login.Code)
	}
}

func TestLoginAttemptsDrainThePasswordPostBucket(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	for range 20 {
		f.graphQL("", `query { __typename }`)
	}

	if status := f.do(t.Context(), http.MethodPost, "/oauth/password", "", "").Code; status != http.StatusTooManyRequests {
		t.Fatalf("password post status = %d after logins drained the bucket, want 429", status)
	}
}

func TestPasswordPostsDoNotDrainTheOAuthBucket(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	for range 20 {
		f.do(t.Context(), http.MethodPost, "/oauth/password", "", "")
	}

	if status := f.sendOAuthRequests(); status != http.StatusNoContent {
		t.Fatalf("oauth requests got status %d after password posts were throttled, want 204", status)
	}
}

func TestUnthrottledOAuthRoutesBypassBothLimiters(t *testing.T) {
	var reached atomic.Int32
	f := newOAuthFixture(t, &reached)
	for range 100 {
		f.do(t.Context(), http.MethodPost, "/oauth/throttled", "", "")
	}

	response := f.do(t.Context(), http.MethodPost, "/oauth/open", "", "")

	if response.Code != http.StatusNoContent {
		t.Fatalf("unthrottled route status = %d, want 204", response.Code)
	}
}

func newSessionRouteFixture(t *testing.T) *fixture {
	t.Helper()
	probe := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, _ := httpapi.PrincipalFrom(r.Context())
		if principal.Authenticated {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return newFixture(t, func(config *httpapi.Config) {
		config.OAuth = []httpapi.Route{{Pattern: "POST /oauth/session-probe", Handler: probe, Session: true}}
	})
}

func TestSessionRouteSeesTheSignedInUserFromTheSessionCookie(t *testing.T) {
	f := newSessionRouteFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)

	response := f.send(http.MethodPost, "/oauth/session-probe", map[string]string{"Cookie": cookie.Name + "=" + cookie.Value, "Origin": publicURL}, "")

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want the handler to see an authenticated principal", response.Code)
	}
}

func TestSessionRouteLetsAnAnonymousCallerReachTheHandlerUnauthenticated(t *testing.T) {
	f := newSessionRouteFixture(t)

	response := f.send(http.MethodPost, "/oauth/session-probe", map[string]string{"Origin": publicURL}, "")

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want the handler reached with an anonymous principal", response.Code)
	}
}

func TestSessionRouteRefusesForeignAndMissingOriginsEvenWithAValidSession(t *testing.T) {
	f := newSessionRouteFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	origins := map[string]string{"foreign origin": foreignOrigin, "missing origin": ""}

	for name, origin := range origins {
		t.Run(name, func(t *testing.T) {
			headers := map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}
			if origin != "" {
				headers["Origin"] = origin
			}

			response := f.send(http.MethodPost, "/oauth/session-probe", headers, "")

			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.Code)
			}
		})
	}
}

func TestSessionRouteRefusesCredentialsThatAreNotJWTs(t *testing.T) {
	f := newSessionRouteFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeReadWrite)

	response := f.send(http.MethodPost, "/oauth/session-probe", map[string]string{"Authorization": bearer(key), "Origin": publicURL}, "")

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for an API key", response.Code)
	}
}

func TestUIResponsesCarryTheFramingAndContentSecurityHeaders(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	f := newFixture(t, func(config *httpapi.Config) { config.UI = ui })

	for _, path := range []string{"/", "/consent", "/transactions"} {
		response := f.get(path)

		policy := response.Header().Get("Content-Security-Policy")
		if response.Code != http.StatusOK || !strings.Contains(policy, "frame-ancestors 'none'") || !strings.Contains(policy, "form-action 'self'") {
			t.Fatalf("%s: status %d policy %q, want the strict UI policy", path, response.Code, policy)
		}
		if response.Header().Get("X-Frame-Options") != "DENY" || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Referrer-Policy") != "same-origin" {
			t.Fatalf("%s: headers = %v, want DENY, nosniff and same-origin", path, response.Header())
		}
	}
}

func TestAPIRoutesAreNotServedByTheUIHandler(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	f := newFixture(t, func(config *httpapi.Config) { config.UI = ui })

	if response := f.get("/healthz"); response.Code != http.StatusOK || response.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("healthz status %d headers %v, want the health handler without UI headers", response.Code, response.Header())
	}
	for _, path := range []string{"/v1/session", "/v1/unknown", "/.well-known/openid-configuration", "/oauth/unknown", "/graphql/x", "/mcp/x"} {
		if response := f.get(path); response.Code != http.StatusNotFound && response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s status = %d, want an API 404 or 405 rather than the app shell", path, response.Code)
		}
	}
}

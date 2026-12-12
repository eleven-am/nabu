package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

func (f *fixture) graphQLWithCookie(origin string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	merged := map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}
	if origin != "" {
		merged["Origin"] = origin
	}
	for name, value := range headers {
		merged[name] = value
	}
	return f.send(http.MethodPost, "/graphql", merged, f.graphQLBody(viewerQuery))
}

func TestGraphQLAcceptsTheSessionCookieFromTheOwnOrigin(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	response := f.graphQLWithCookie(publicURL, f.sessionCookieFor(alice), nil)

	if body := bodyOf(t, response); response.Code != http.StatusOK || strings.Contains(body, `"errors"`) {
		t.Fatalf("status %d body %s, want a successful GraphQL response", response.Code, body)
	}
}

func TestGraphQLRefusesTheSessionCookieFromOtherOrigins(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	origins := map[string]string{"foreign origin": foreignOrigin, "missing origin": ""}

	for name, origin := range origins {
		t.Run(name, func(t *testing.T) {
			response := f.graphQLWithCookie(origin, cookie, nil)

			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", response.Code)
			}
		})
	}
}

func TestGraphQLAcceptsOnlyAJWTInTheSessionCookie(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	response := f.graphQLWithCookie(publicURL, &http.Cookie{Name: sessionCookieName, Value: key}, nil)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for an api key carried in the cookie", response.Code)
	}
}

func TestMCPIgnoresTheSessionCookie(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)

	response := f.send(http.MethodPost, "/mcp", map[string]string{"Origin": publicURL, "Cookie": cookie.Name + "=" + cookie.Value}, "{}")

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: /mcp accepts bearer credentials only", response.Code)
	}
}

func TestAuthorizationHeaderWinsOverTheSessionCookie(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	t.Run("an invalid header is not rescued by a valid cookie", func(t *testing.T) {
		response := f.graphQLWithCookie(publicURL, cookie, map[string]string{"Authorization": bearer("not.a.jwt")})

		if response.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", response.Code)
		}
	})
	t.Run("a valid header is not blocked by a cookie from a foreign origin", func(t *testing.T) {
		response := f.graphQLWithCookie(foreignOrigin, cookie, map[string]string{"Authorization": bearer(key)})

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: the cookie is ignored when a header is present", response.Code)
		}
	})
}

func TestExpiredSessionCookieIsRejected(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	f.env.Clock.Advance(time.Hour + time.Minute)

	response := f.graphQLWithCookie(publicURL, cookie, nil)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for an expired session", response.Code)
	}
}

type contextProbe struct {
	mu       sync.Mutex
	deadline time.Time
	has      bool
}

func (p *contextProbe) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.deadline, p.has = r.Context().Deadline()
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestPrincipalDeadlineIsTheCredentialExpiryCappedAtFifteenMinutes(t *testing.T) {
	probe := &contextProbe{}
	f := newFixture(t, func(c *httpapi.Config) { c.GraphQL = probe.handler() })
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	token := bearer(f.jwtFor(alice))

	f.graphQL(token, viewerQuery)
	assertDeadlineWithin(t, probe, 14*time.Minute, 15*time.Minute, "a fresh one hour token")

	f.env.Clock.Advance(50 * time.Minute)
	f.graphQL(token, viewerQuery)
	assertDeadlineWithin(t, probe, 9*time.Minute, 10*time.Minute, "a token with ten minutes left")
}

func TestAnonymousRequestsCarryNoDeadline(t *testing.T) {
	probe := &contextProbe{}
	f := newFixture(t, func(c *httpapi.Config) { c.GraphQL = probe.handler() })

	f.graphQL("", viewerQuery)

	if probe.has {
		t.Fatalf("anonymous request carries deadline %v, want none so live sockets are refused", probe.deadline)
	}
}

func assertDeadlineWithin(t *testing.T, probe *contextProbe, lower, upper time.Duration, scenario string) {
	t.Helper()
	probe.mu.Lock()
	defer probe.mu.Unlock()
	remaining := time.Until(probe.deadline)
	if !probe.has || remaining < lower || remaining > upper {
		t.Fatalf("%s: deadline in %v (set %v), want between %v and %v", scenario, remaining, probe.has, lower, upper)
	}
}

func TestGraphQLGetRouteAuthenticatesLikePost(t *testing.T) {
	f := newFixture(t)

	response := f.send(http.MethodGet, "/graphql", map[string]string{"Authorization": bearer("not.a.jwt")}, "")

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: GET /graphql must sit behind the same authentication", response.Code)
	}
}

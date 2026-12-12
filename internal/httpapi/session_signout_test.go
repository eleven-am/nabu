package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

func (f *fixture) logOutWith(origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
	f.t.Helper()
	headers := map[string]string{"Origin": origin}
	if cookie != nil {
		headers["Cookie"] = cookie.Name + "=" + cookie.Value
	}
	return f.send(http.MethodDelete, httpapi.SessionPath, headers, "")
}

func requireClearedCookie(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	cookie := cookieNamed(t, response, sessionCookieName)
	if response.Code != http.StatusNoContent || cookie.Value != "" || cookie.MaxAge >= 0 {
		t.Fatalf("status %d cookie %+v, want 204 and an expired, empty cookie", response.Code, cookie)
	}
}

func requireSessionAccepted(t *testing.T, f *fixture, cookie *http.Cookie) {
	t.Helper()
	response := f.graphQLWithCookie(publicURL, cookie, nil)
	if body := bodyOf(t, response); response.Code != http.StatusOK || strings.Contains(body, `"errors"`) {
		t.Fatalf("status %d body %s, want the session still accepted", response.Code, body)
	}
}

func TestLogOutEndsTheBrowserSessionOnEveryDevice(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	laptop := f.sessionCookieFor(alice)
	phone := f.sessionCookieFor(alice)

	requireClearedCookie(t, f.logOutWith(publicURL, laptop))

	for name, copied := range map[string]*http.Cookie{"the signed-out cookie": laptop, "another device's cookie": phone} {
		t.Run(name, func(t *testing.T) {
			if response := f.graphQLWithCookie(publicURL, copied, nil); response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 for a session ended by sign-out", response.Code)
			}
		})
	}
	requireSessionAccepted(t, f, f.sessionCookieFor(alice))
}

func TestLogOutKeepsApiKeysWorking(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	requireClearedCookie(t, f.logOutWith(publicURL, f.sessionCookieFor(alice)))

	response := f.graphQL(bearer(key), viewerQuery)
	if body := bodyOf(t, response); response.Code != http.StatusOK || strings.Contains(body, `"errors"`) {
		t.Fatalf("status %d body %s, want the api key still accepted", response.Code, body)
	}
}

func TestLogOutWithoutAnAuthenticCookieClearsItAndEndsNoSession(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	kept := f.sessionCookieFor(alice)
	key, _ := f.apiKeyFor(alice, store.ScopeReadWrite)
	replaced, err := f.env.Deps.Tokens.Issue(alice.ID.String(), -1)
	if err != nil {
		t.Fatalf("issue a replaced jwt: %v", err)
	}
	cases := map[string]*http.Cookie{
		"no cookie":                     nil,
		"a malformed cookie":            {Name: sessionCookieName, Value: "not-a-token"},
		"an api key cookie":             {Name: sessionCookieName, Value: key},
		"a jwt of replaced credentials": {Name: sessionCookieName, Value: replaced.Value},
	}

	for name, presented := range cases {
		t.Run(name, func(t *testing.T) {
			requireClearedCookie(t, f.logOutWith(publicURL, presented))
			requireSessionAccepted(t, f, kept)
		})
	}
}

func TestLogOutFromAForeignOriginIsRefusedAndEndsNoSession(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)

	response := f.logOutWith(foreignOrigin, cookie)

	if response.Code != http.StatusForbidden || len(response.Result().Cookies()) != 0 {
		t.Fatalf("status %d cookies %v, want 403 and no cookie", response.Code, response.Result().Cookies())
	}
	requireSessionAccepted(t, f, cookie)
}

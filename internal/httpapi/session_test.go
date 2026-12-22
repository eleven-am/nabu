package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	sessionCookieName = "__Host-nabu_session"
	foreignOrigin     = "https://evil.test"
)

var sessionCookieMaxAge = int(config.SessionCookieLifetime / time.Second)

type sessionFailureBody struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

func (f *fixture) send(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	request := httptest.NewRequestWithContext(f.t.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	return recorder
}

func (f *fixture) logIn(origin, username, password string) *httptest.ResponseRecorder {
	f.t.Helper()
	body := `{"username":"` + username + `","password":"` + password + `"}`
	return f.send(http.MethodPost, httpapi.SessionPath, map[string]string{"Origin": origin}, body)
}

func (f *fixture) sessionCookieFor(user storetest.TestUser) *http.Cookie {
	f.t.Helper()
	response := f.logIn(publicURL, user.Username, storetest.Password)
	return cookieNamed(f.t, response, sessionCookieName)
}

func cookieNamed(t *testing.T, response *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("response sets no %s cookie; headers %v", name, response.Header())
	return nil
}

func failureOf(t *testing.T, response *httptest.ResponseRecorder) sessionFailureBody {
	t.Helper()
	var failure sessionFailureBody
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode failure body %q: %v", response.Body.String(), err)
	}
	return failure
}

func TestLogInSetsHardenedSessionCookieAndKeepsTheTokenOutOfTheBody(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	response := f.logIn(publicURL, alice.Username, storetest.Password)

	if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
		t.Fatalf("status %d body %q, want 204 with an empty body", response.Code, response.Body.String())
	}
	cookie := cookieNamed(t, response, sessionCookieName)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
		t.Fatalf("cookie %+v, want HttpOnly, Secure, SameSite=Strict and Path=/", cookie)
	}
	if cookie.MaxAge != sessionCookieMaxAge {
		t.Fatalf("Max-Age = %d, want %d: the cookie outlives its token so an expired token is still presented and refused", cookie.MaxAge, sessionCookieMaxAge)
	}
	if cookie.Domain != "" {
		t.Fatalf("Domain = %q, a __Host- cookie must not set one", cookie.Domain)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestSessionCookieIsPlainOverALoopbackHTTPPublicURL(t *testing.T) {
	loopback := "http://127.0.0.1:8080"
	f := newFixture(t, func(c *httpapi.Config) { c.Deps.Endpoints = config.NewEndpoints(loopback) })
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	response := f.logIn(loopback, alice.Username, storetest.Password)

	cookie := cookieNamed(t, response, "nabu_session")
	if cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie %+v, want HttpOnly and SameSite=Strict without Secure", cookie)
	}
}

func TestLogInRejectsWrongPasswordWithoutACookie(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	response := f.logIn(publicURL, alice.Username, "not the password")

	failure := failureOf(t, response)
	if response.Code != http.StatusUnauthorized || failure.Reason != "INVALID_CREDENTIALS" {
		t.Fatalf("status %d failure %+v, want 401 INVALID_CREDENTIALS", response.Code, failure)
	}
	if len(response.Result().Cookies()) != 0 {
		t.Fatalf("cookies %v, want none after a failed login", response.Result().Cookies())
	}
}

func TestSignUpStartsASessionAndReusesTheStoreRefusals(t *testing.T) {
	f := newFixture(t)
	origin := map[string]string{"Origin": publicURL}

	first := f.send(http.MethodPost, httpapi.SignUpPath, origin, `{"email":"alice@nabu.test","username":"alice","password":"correct horse battery"}`)
	weak := f.send(http.MethodPost, httpapi.SignUpPath, origin, `{"email":"bob@nabu.test","username":"bob","password":"short"}`)
	uninvited := f.send(http.MethodPost, httpapi.SignUpPath, origin, `{"email":"carol@nabu.test","username":"carol","password":"correct horse battery"}`)

	if first.Code != http.StatusNoContent || cookieNamed(t, first, sessionCookieName).Value == "" {
		t.Fatalf("first signup status %d, want 204 with a session cookie", first.Code)
	}
	if got := failureOf(t, weak); weak.Code != http.StatusBadRequest || got.Reason != "WEAK_PASSWORD" || got.Code == "" || got.Message == "" {
		t.Fatalf("weak password: status %d failure %+v, want 400 WEAK_PASSWORD", weak.Code, got)
	}
	if got := failureOf(t, uninvited); uninvited.Code != http.StatusBadRequest || got.Reason != "INVITE_REQUIRED" {
		t.Fatalf("uninvited signup: status %d failure %+v, want 400 INVITE_REQUIRED", uninvited.Code, got)
	}
}

func TestSignUpAcceptsAnInviteCode(t *testing.T) {
	f := newFixture(t)
	admin := f.env.AddUser(t, "admin", store.RoleAdmin)
	invite, err := store.Mutate(t.Context(), f.env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: "bob@nabu.test"})
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}

	response := f.send(http.MethodPost, httpapi.SignUpPath, map[string]string{"Origin": publicURL},
		`{"email":"bob@nabu.test","username":"bob","password":"correct horse battery","inviteCode":"`+invite.Code+`"}`)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status %d body %s, want 204", response.Code, response.Body.String())
	}
}

func TestSessionBodiesAreStrict(t *testing.T) {
	f := newFixture(t)
	origin := map[string]string{"Origin": publicURL}
	cases := map[string]string{
		"not json":      `username=alice`,
		"unknown field": `{"username":"alice","password":"correct horse battery","role":"admin"}`,
		"oversized":     `{"username":"` + strings.Repeat("a", 5000) + `"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			response := f.send(http.MethodPost, httpapi.SessionPath, origin, body)

			if got := failureOf(t, response); response.Code != http.StatusBadRequest || got.Code != "BAD_REQUEST" {
				t.Fatalf("status %d failure %+v, want 400 BAD_REQUEST", response.Code, got)
			}
		})
	}
}

func TestSessionEndpointsRefuseForeignAndMissingOrigins(t *testing.T) {
	f := newFixture(t)
	f.env.AddUser(t, "alice", store.RoleMember)
	body := `{"username":"alice","password":"` + storetest.Password + `"}`
	requests := map[string][2]string{
		"log in":  {http.MethodPost, httpapi.SessionPath},
		"sign up": {http.MethodPost, httpapi.SignUpPath},
		"log out": {http.MethodDelete, httpapi.SessionPath},
	}
	origins := map[string]map[string]string{
		"foreign origin": {"Origin": foreignOrigin},
		"no origin":      {},
	}

	for requestName, request := range requests {
		for originName, headers := range origins {
			t.Run(requestName+" with "+originName, func(t *testing.T) {
				response := f.send(request[0], request[1], headers, body)

				if response.Code != http.StatusForbidden || len(response.Result().Cookies()) != 0 {
					t.Fatalf("status %d cookies %v, want 403 and no cookie", response.Code, response.Result().Cookies())
				}
			})
		}
	}
}

func TestLogOutClearsTheSessionCookie(t *testing.T) {
	f := newFixture(t)

	response := f.send(http.MethodDelete, httpapi.SessionPath, map[string]string{"Origin": publicURL}, "")

	cookie := cookieNamed(t, response, sessionCookieName)
	if response.Code != http.StatusNoContent || cookie.Value != "" || cookie.MaxAge >= 0 || !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("status %d cookie %+v, want 204 and an expired, empty, flagged cookie", response.Code, cookie)
	}
}

func TestSessionEndpointsShareTheAnonymousRateLimit(t *testing.T) {
	f := newFixture(t)
	f.env.AddUser(t, "alice", store.RoleMember)
	var statuses []int

	for range 12 {
		statuses = append(statuses, f.logIn(publicURL, "alice", "wrong password").Code)
	}

	if statuses[0] != http.StatusUnauthorized || statuses[len(statuses)-1] != http.StatusTooManyRequests {
		t.Fatalf("statuses %v, want logins to start at 401 and end at 429", statuses)
	}
	limited := f.logIn(publicURL, "alice", "wrong password")
	if limited.Header().Get("Retry-After") == "" {
		t.Fatalf("limited response lacks Retry-After: %v", limited.Header())
	}
}

func TestAnAPIKeyGrantsNothingOnTheAccountPaths(t *testing.T) {
	f := newFixture(t)
	admin := f.env.AddUser(t, "alice", store.RoleAdmin)
	key, _ := f.apiKeyFor(admin, store.ScopeReadWrite)
	headers := map[string]string{"Origin": publicURL, "Authorization": "Bearer " + key}

	signUp := f.send(http.MethodPost, httpapi.SignUpPath, headers, `{"email":"mallory@nabu.test","username":"mallory","password":"correct horse battery"}`)
	logIn := f.send(http.MethodPost, httpapi.SessionPath, headers, `{"username":"alice","password":"not the password"}`)

	if reason := failureOf(t, signUp).Reason; reason != "INVITE_REQUIRED" {
		t.Fatalf("sign up with an api key: %d %s, want INVITE_REQUIRED", signUp.Code, signUp.Body.String())
	}
	if reason := failureOf(t, logIn).Reason; reason != "INVALID_CREDENTIALS" {
		t.Fatalf("log in with an api key: %d %s, want INVALID_CREDENTIALS", logIn.Code, logIn.Body.String())
	}
	users, err := f.env.System.Users.Count(t.Context())
	if err != nil || users != 1 {
		t.Fatalf("%d users (error %v), want 1", users, err)
	}
}

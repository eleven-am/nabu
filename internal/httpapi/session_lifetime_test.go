package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	liveUnauthenticated = 4401
	sessionHalfLife     = 30 * time.Minute
)

func TestAnEndedSessionIsAnsweredWithUnauthenticated(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	ended := map[string]func() *http.Cookie{
		"an expired session": func() *http.Cookie {
			cookie := f.sessionCookieFor(alice)
			f.env.Clock.Advance(time.Hour + time.Minute)
			return cookie
		},
		"a session signed out everywhere": func() *http.Cookie {
			cookie := f.sessionCookieFor(alice)
			requireClearedCookie(t, f.logOutWith(publicURL, f.sessionCookieFor(alice)))
			return cookie
		},
	}

	for name, endedSession := range ended {
		t.Run(name, func(t *testing.T) {
			cookie := endedSession()
			headers := map[string]string{"Origin": publicURL, "Cookie": cookie.Name + "=" + cookie.Value}

			if response := f.graphQLWithCookie(publicURL, cookie, nil); response.Code != http.StatusUnauthorized {
				t.Fatalf("graphql status = %d, want 401", response.Code)
			}
			if response := f.send(http.MethodGet, "/v1/statements/all.pdf", headers, ""); response.Code != http.StatusUnauthorized {
				t.Fatalf("statement status = %d, want 401", response.Code)
			}
		})
	}
}

func TestALiveConnectionWithoutASessionIsRefusedAsUnauthenticated(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	expired := f.sessionCookieFor(alice)
	f.env.Clock.Advance(time.Hour + time.Minute)
	server := startLiveServer(t, f)
	presented := map[string]http.Header{
		"no credential":          {},
		"an expired session":     sessionHeader(expired),
		"a malformed credential": {"Authorization": {bearer("not.a.jwt")}},
	}

	for name, header := range presented {
		t.Run(name, func(t *testing.T) {
			conn := server.dial(t, header)

			require.Equal(t, liveUnauthenticated, server.initialise(t, conn), "the socket must close with 4401 before the acknowledgement")
		})
	}
}

func TestALiveConnectionEndsAsUnauthenticatedWhenItsSessionExpires(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	f.env.Clock.Advance(time.Hour - 2*time.Second)
	server := startLiveServer(t, f)

	open := server.dial(t, sessionHeader(cookie))
	require.Equal(t, "connection_ack", server.acknowledged(t, open))
	require.Equal(t, liveUnauthenticated, closeCodeOf(t, open, 5*time.Second), "an expiring session closes its socket with 4401")

	f.env.Clock.Advance(time.Minute)
	reconnect := server.dial(t, sessionHeader(cookie))
	require.Equal(t, liveUnauthenticated, server.initialise(t, reconnect), "the reconnect with the expired session must be refused with 4401, not an HTTP 401 the browser cannot read")
}

func TestASessionPastHalfItsLifeIsRenewed(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	cookie := f.sessionCookieFor(alice)
	f.env.Clock.Advance(sessionHalfLife + time.Minute)

	response := f.graphQLWithCookie(publicURL, cookie, nil)

	renewed := cookieNamed(t, response, sessionCookieName)
	if renewed.Value == "" || renewed.Value == cookie.Value || renewed.MaxAge != sessionCookieMaxAge || !renewed.HttpOnly || renewed.SameSite != http.SameSiteStrictMode {
		t.Fatalf("renewed cookie %+v, want a fresh HttpOnly SameSite=Strict cookie with the long session Max-Age", renewed)
	}
	f.env.Clock.Advance(sessionHalfLife + time.Minute)
	if response := f.graphQLWithCookie(publicURL, cookie, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want the original token expired", response.Code)
	}
	requireSessionAccepted(t, f, renewed)
}

func TestASessionIsRenewedOnlyWhenItShould(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)
	cases := map[string]func() *httptest.ResponseRecorder{
		"a session before half its life": func() *httptest.ResponseRecorder {
			cookie := f.sessionCookieFor(alice)
			f.env.Clock.Advance(sessionHalfLife - time.Minute)
			return f.graphQLWithCookie(publicURL, cookie, nil)
		},
		"a revoked session": func() *httptest.ResponseRecorder {
			cookie := f.sessionCookieFor(alice)
			requireClearedCookie(t, f.logOutWith(publicURL, f.sessionCookieFor(alice)))
			f.env.Clock.Advance(sessionHalfLife + time.Minute)
			return f.graphQLWithCookie(publicURL, cookie, nil)
		},
		"an api key": func() *httptest.ResponseRecorder {
			return f.graphQL(bearer(key), viewerQuery)
		},
		"a session token sent as a bearer header": func() *httptest.ResponseRecorder {
			token := f.jwtFor(alice)
			f.env.Clock.Advance(sessionHalfLife + time.Minute)
			return f.graphQL(bearer(token), viewerQuery)
		},
	}

	for name, request := range cases {
		t.Run(name, func(t *testing.T) {
			response := request()

			for _, cookie := range response.Result().Cookies() {
				if cookie.Name == sessionCookieName {
					t.Fatalf("status %d set session cookie %+v, want none", response.Code, cookie)
				}
			}
		})
	}
}

func sessionHeader(cookie *http.Cookie) http.Header {
	return http.Header{"Origin": {publicURL}, "Host": {strings.TrimPrefix(publicURL, "https://")}, "Cookie": {cookie.Name + "=" + cookie.Value}}
}

func (s liveServer) dial(t *testing.T, header http.Header) *websocket.Conn {
	t.Helper()
	header = header.Clone()
	header.Set("Sec-WebSocket-Protocol", "graphql-transport-ws")
	conn, response, err := websocket.DefaultDialer.Dial(s.url, header)
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("the live upgrade failed with HTTP %d (%v): the client sees only an abnormal close and keeps retrying", status, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (s liveServer) acknowledged(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	s.sendInit(t, conn)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(liveMessageWait)))
	var message liveMessage
	require.NoError(t, conn.ReadJSON(&message))
	return message.Type
}

func (s liveServer) initialise(t *testing.T, conn *websocket.Conn) int {
	t.Helper()
	s.sendInit(t, conn)
	return closeCodeOf(t, conn, liveMessageWait)
}

func (s liveServer) sendInit(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	var body struct {
		Extensions struct {
			Golem json.RawMessage `json:"golem"`
		} `json:"extensions"`
	}
	require.NoError(t, json.Unmarshal([]byte(s.f.graphQLBody(liveSyncRunsQuery)), &body))
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type":    "connection_init",
		"payload": map[string]any{"timezone": "Europe/Paris", "golem": body.Extensions.Golem},
	}))
}

func closeCodeOf(t *testing.T, conn *websocket.Conn, wait time.Duration) int {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(wait)))
	for {
		_, payload, err := conn.ReadMessage()
		var closed *websocket.CloseError
		if errors.As(err, &closed) {
			return closed.Code
		}
		require.NoError(t, err, "the socket ended without a close frame")
		t.Logf("message before close: %s", payload)
	}
}

func TestASessionSignedInAgainAfterSigningOutEverywhereIsRenewedAtItsCredentialVersion(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	requireClearedCookie(t, f.logOutWith(publicURL, f.sessionCookieFor(alice)))
	cookie := f.sessionCookieFor(alice)
	f.env.Clock.Advance(sessionHalfLife + time.Minute)

	renewed := cookieNamed(t, f.graphQLWithCookie(publicURL, cookie, nil), sessionCookieName)

	f.env.Clock.Advance(sessionHalfLife + time.Minute)
	requireSessionAccepted(t, f, renewed)
}

func TestRefusedLiveUpgradesAreRateLimitedLikeAnonymousRequests(t *testing.T) {
	f := newFixture(t)
	headers := map[string]string{
		"Authorization":         bearer("not.a.jwt"),
		"Connection":            "Upgrade",
		"Upgrade":               "websocket",
		"Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
	}

	var last *httptest.ResponseRecorder
	for range 11 {
		last = f.send(http.MethodGet, "/graphql", headers, "")
	}

	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d after a burst of refused upgrades, want 429", last.Code)
	}
}

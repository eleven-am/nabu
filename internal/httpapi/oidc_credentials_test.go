package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

func TestOIDCModeRefusesEveryBuiltinCredential(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.signedIn()
	user := f.env.AddUser(t, "local", store.RoleAdmin)
	key, _ := proxyFixture{fixture: f.fixture}.apiKeyForInternal(user)
	cookie := &http.Cookie{Name: sessionCookieName, Value: f.jwtFor(user)}
	cases := map[string]map[string]string{
		"an api key on graphql":        {"Authorization": bearer(key)},
		"a builtin session bearer":     {"Authorization": bearer(f.jwtFor(user))},
		"a builtin session cookie":     {"Origin": publicURL, "Cookie": cookie.Name + "=" + cookie.Value},
		"an api key on the statements": {"Authorization": bearer(key), "Path": httpapi.AllAccountsStatementPath},
	}

	for name, headers := range cases {
		t.Run(name, func(t *testing.T) {
			path := "/graphql"
			method, body := http.MethodPost, f.graphQLBody(viewerQuery)
			if documentPath, isDocument := headers["Path"]; isDocument {
				delete(headers, "Path")
				path, method, body = documentPath, http.MethodGet, ""
			}

			response := f.send(method, path, headers, body)

			require.Equal(t, http.StatusUnauthorized, response.Code, bodyOf(t, response))
		})
	}
}

func TestAnOIDCSessionIsRenewedButNeverPastTheMaximumAge(t *testing.T) {
	f := newOIDCFixture(t, "")
	session := f.signedIn()
	start := f.env.Clock.Now()
	renewals := 0

	for step := 0; step < 8; step++ {
		f.env.Clock.Advance(40 * time.Minute)
		response := f.graphQLWith(session, viewerQuery)
		if f.env.Clock.Now().Sub(start) >= oidcSessionMaxAge {
			require.Equal(t, http.StatusUnauthorized, response.Code, "the session outlived the maximum age")
			require.Positive(t, renewals)
			return
		}
		requireAnswered(t, response)
		for _, cookie := range response.Result().Cookies() {
			if cookie.Name == sessionCookieName {
				renewals++
				session = cookie
			}
		}
	}
	require.Fail(t, "the maximum age was never reached")
}

func TestSigningOutOfOIDCNeedsAPostFromTheOwnOrigin(t *testing.T) {
	f := newOIDCFixture(t, "")
	session := f.signedIn()
	cookieHeader := map[string]string{"Cookie": session.Name + "=" + session.Value}

	require.Equal(t, http.StatusMethodNotAllowed, f.send(http.MethodGet, config.OIDCSignOutPath, cookieHeader, "").Code)
	require.Equal(t, http.StatusForbidden, f.send(http.MethodPost, config.OIDCSignOutPath, cookieHeader, "").Code)
	foreign := map[string]string{"Cookie": cookieHeader["Cookie"], "Origin": "https://evil.test"}
	require.Equal(t, http.StatusForbidden, f.send(http.MethodPost, config.OIDCSignOutPath, foreign, "").Code)
	requireAnswered(t, f.graphQLWith(session, viewerQuery))
}

func TestAnAccessTokenIsHeldToTheRequiredGroupWhenItCarriesNoGroups(t *testing.T) {
	f := newOIDCFixture(t, "nabu-users")
	f.provider.idToken = jwt.MapClaims{"groups": []string{"nabu-users"}}
	f.signedIn()

	require.Equal(t, http.StatusUnauthorized, f.mcpStatus(f.provider.accessToken(nil, "at+jwt")))
	require.Equal(t, http.StatusUnauthorized, f.mcpStatus(f.provider.accessToken(jwt.MapClaims{"groups": []string{"staff"}}, "at+jwt")))
	require.Equal(t, http.StatusBadRequest, f.mcpStatus(f.provider.accessToken(jwt.MapClaims{"groups": []string{"nabu-users"}}, "at+jwt")))
}

func TestAnAccessTokenSyncsTheAdminRole(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.env.AddUser(t, "first", store.RoleAdmin)
	f.provider.idToken = jwt.MapClaims{"groups": []string{oidcAdminGroup}}
	f.signedIn()
	require.Equal(t, store.RoleAdmin, userBySubject(t, f.fixture, "sub-1").role)

	f.mcpStatus(f.provider.accessToken(jwt.MapClaims{"groups": []string{"staff"}}, "at+jwt"))

	require.Equal(t, store.RoleMember, userBySubject(t, f.fixture, "sub-1").role)
}

func TestAnAccessTokenWithoutGroupsLeavesTheAdminRoleAlone(t *testing.T) {
	f := newOIDCFixture(t, "")
	f.env.AddUser(t, "first", store.RoleAdmin)
	f.provider.idToken = jwt.MapClaims{"groups": []string{oidcAdminGroup}}
	f.signedIn()
	require.Equal(t, store.RoleAdmin, userBySubject(t, f.fixture, "sub-1").role)

	f.mcpStatus(f.provider.accessToken(jwt.MapClaims{}, "at+jwt"))

	require.Equal(t, store.RoleAdmin, userBySubject(t, f.fixture, "sub-1").role)
}

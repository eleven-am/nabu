package config

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func proxyEnv(overrides map[string]string) map[string]string {
	env := withEnv(map[string]string{
		"NABU_AUTH_MODE":       "proxy",
		"NABU_PROXY_ISSUER":    "https://idp.example.com/application/o/nabu/",
		"NABU_TRUSTED_PROXIES": "10.0.0.0/8",
	})
	for key, value := range overrides {
		env[key] = value
	}
	return env
}

func TestLoadDefaultsToBuiltinAuthentication(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)

	assert.Equal(t, Auth{Mode: AuthBuiltin, Profile: ProfileIsis, ReadScope: "nabu:read", WriteScope: "nabu:write"}, cfg.Auth)
	assert.Equal(t, Proxy{}, cfg.Proxy)
}

func TestLoadReadsTheProxySettings(t *testing.T) {
	cfg, err := load(proxyEnv(map[string]string{
		"NABU_PROXY_SIGN_OUT_URL":         "https://idp.example.com/sign-out?next=/",
		"NABU_PROXY_AUTHORIZATION_SERVER": "https://idp.example.com/",
	}))
	require.NoError(t, err)

	assert.Equal(t, Auth{
		Mode: AuthProxy, Profile: ProfileIsis,
		ReadScope: "nabu:read", WriteScope: "nabu:write", BrowserReadScope: "nabu:browser.read", BrowserWriteScope: "nabu:browser.write",
		BrowserAdminScope: "nabu:browser.admin", SignOutURL: "https://idp.example.com/sign-out?next=/",
	}, cfg.Auth)
	assert.Equal(t, Proxy{
		AssertionHeader:     "X-Isis-Assertion",
		Issuer:              "https://idp.example.com/application/o/nabu/",
		Audience:            "https://nabu.example.com",
		TokenType:           "isis-assertion+jwt",
		GroupsClaim:         []string{"groups"},
		AuthorizationServer: "https://idp.example.com",
		SocketLifetime:      10 * time.Minute,
	}, cfg.Proxy)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, cfg.TrustedProxies)
}

func TestLoadRefusesLegacyGroupsInIsisProxyMode(t *testing.T) {
	for _, key := range []string{"NABU_AUTH_REQUIRED_GROUP", "NABU_AUTH_ADMIN_GROUP"} {
		for _, value := range []string{"", "nabu-users"} {
			t.Run(key+"="+value, func(t *testing.T) {
				_, err := load(proxyEnv(map[string]string{key: value}))
				require.ErrorContains(t, err, key+":")
				require.ErrorContains(t, err, "scope grants")
			})
		}
	}
}

func TestLoadReadsIsisBrowserScopesSeparatelyFromMCPScopes(t *testing.T) {
	cfg, err := load(proxyEnv(map[string]string{
		"NABU_BROWSER_READ_SCOPE":  "ledger:view",
		"NABU_BROWSER_WRITE_SCOPE": "ledger:edit",
		"NABU_BROWSER_ADMIN_SCOPE": "ledger:admin",
	}))
	require.NoError(t, err)
	assert.Equal(t, "ledger:view", cfg.Auth.BrowserReadScope)
	assert.Equal(t, "ledger:edit", cfg.Auth.BrowserWriteScope)
	assert.Equal(t, "ledger:admin", cfg.Auth.BrowserAdminScope)
	assert.Equal(t, "nabu:read", cfg.Auth.ReadScope)
	assert.Equal(t, "nabu:write", cfg.Auth.WriteScope)
}

func TestLoadRejectsAnInvalidBrowserAdminScope(t *testing.T) {
	for _, scope := range []string{"nabu:browser.read", "nabu:browser.write", "nabu:read", "nabu:write", "two scopes"} {
		t.Run(scope, func(t *testing.T) {
			_, err := load(proxyEnv(map[string]string{"NABU_BROWSER_ADMIN_SCOPE": scope}))
			require.ErrorContains(t, err, "NABU_BROWSER_ADMIN_SCOPE")
		})
	}
}

func TestLoadKeepsLegacyGroupsForStandardProxyAndOIDC(t *testing.T) {
	for name, settings := range map[string]func(map[string]string) map[string]string{
		"standard proxy": standardEnv, "OIDC": oidcEnv,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := load(settings(map[string]string{
				"NABU_AUTH_ADMIN_GROUP":    " nabu-admins ",
				"NABU_AUTH_REQUIRED_GROUP": "nabu-users",
				"NABU_BROWSER_ADMIN_SCOPE": "nabu:browser.admin",
			}))
			require.NoError(t, err)
			assert.Equal(t, "nabu-admins", cfg.Auth.AdminGroup)
			assert.Equal(t, "nabu-users", cfg.Auth.RequiredGroup)
			assert.Empty(t, cfg.Auth.BrowserAdminScope)
		})
	}
}

func standardEnv(overrides map[string]string) map[string]string {
	env := proxyEnv(map[string]string{
		"NABU_AUTH_PROFILE":           "standard",
		"NABU_PROXY_ASSERTION_HEADER": "X-Assertion",
	})
	for key, value := range overrides {
		env[key] = value
	}
	return env
}

func TestLoadTakesCustomProxyClaimsAndLifetime(t *testing.T) {
	cfg, err := load(standardEnv(map[string]string{
		"NABU_PROXY_AUDIENCE":        "nabu-app",
		"NABU_PROXY_TOKEN_TYPE":      "at+jwt",
		"NABU_PROXY_GROUPS_CLAIM":    "realm_access.roles",
		"NABU_PROXY_SOCKET_LIFETIME": "3m",
		"NABU_MCP_READ_SCOPE":        "read:nabu",
		"NABU_MCP_WRITE_SCOPE":       "write:nabu",
	}))
	require.NoError(t, err)

	assert.Equal(t, ProfileStandard, cfg.Auth.Profile)
	assert.Equal(t, "X-Assertion", cfg.Proxy.AssertionHeader)
	assert.Equal(t, "nabu-app", cfg.Proxy.Audience)
	assert.Equal(t, "at+jwt", cfg.Proxy.TokenType)
	assert.Equal(t, []string{"realm_access", "roles"}, cfg.Proxy.GroupsClaim)
	assert.Equal(t, 3*time.Minute, cfg.Proxy.SocketLifetime)
	assert.Equal(t, "read:nabu", cfg.Auth.ReadScope)
	assert.Equal(t, "write:nabu", cfg.Auth.WriteScope)
}

func TestTheStandardProfileDefaultsTheAssertionTypeToJWT(t *testing.T) {
	cfg, err := load(standardEnv(nil))
	require.NoError(t, err)

	assert.Equal(t, "JWT", cfg.Proxy.TokenType)
	assert.Equal(t, []string{"groups"}, cfg.Proxy.GroupsClaim)
}

func TestTheIsisProfileAcceptsOnlyItsOwnFixedSettings(t *testing.T) {
	_, err := load(proxyEnv(map[string]string{
		"NABU_PROXY_ASSERTION_HEADER": "x-isis-assertion",
		"NABU_PROXY_TOKEN_TYPE":       "isis-assertion+jwt",
		"NABU_PROXY_GROUPS_CLAIM":     "groups",
	}))
	require.NoError(t, err)

	for key, value := range map[string]string{
		"NABU_PROXY_ASSERTION_HEADER": "X-Assertion",
		"NABU_PROXY_TOKEN_TYPE":       "at+jwt",
		"NABU_PROXY_GROUPS_CLAIM":     "roles",
	} {
		t.Run(key, func(t *testing.T) {
			_, err := load(proxyEnv(map[string]string{key: value}))

			require.ErrorContains(t, err, key)
		})
	}
}

func TestARemovedClaimSettingStopsTheStart(t *testing.T) {
	for _, key := range []string{"NABU_PROXY_EMAIL_CLAIM", "NABU_PROXY_NAME_CLAIM", "NABU_PROXY_SCOPE_CLAIM"} {
		for _, value := range []string{"", "mail"} {
			t.Run(key+"="+value, func(t *testing.T) {
				_, err := load(proxyEnv(map[string]string{key: value}))

				require.ErrorContains(t, err, key+": was removed")
			})
		}
	}
}

func TestLoadRefusesIncompleteProxySettings(t *testing.T) {
	cases := map[string]map[string]string{
		"no assertion header":      {"NABU_PROXY_ASSERTION_HEADER": ""},
		"no issuer":                {"NABU_PROXY_ISSUER": ""},
		"a relative issuer":        {"NABU_PROXY_ISSUER": "idp"},
		"no trusted proxies":       {"NABU_TRUSTED_PROXIES": ""},
		"a bad sign out url":       {"NABU_PROXY_SIGN_OUT_URL": "sign-out"},
		"a bad authorization url":  {"NABU_PROXY_AUTHORIZATION_SERVER": "as"},
		"a tiny socket lifetime":   {"NABU_PROXY_SOCKET_LIFETIME": "1s"},
		"a broken groups path":     {"NABU_PROXY_GROUPS_CLAIM": "a..b"},
		"an unknown mode":          {"NABU_AUTH_MODE": "saml"},
		"an unknown token profile": {"NABU_AUTH_PROFILE": "keycloak"},
	}

	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(standardEnv(overrides))

			require.Error(t, err)
		})
	}
}

func TestProxySettingsAreIgnoredInBuiltinMode(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_PROXY_ISSUER": "not a url"}))

	require.NoError(t, err)
	assert.Equal(t, AuthBuiltin, cfg.Auth.Mode)
}

func oidcEnv(overrides map[string]string) map[string]string {
	env := withEnv(map[string]string{
		"NABU_AUTH_MODE":          "oidc",
		"NABU_OIDC_ISSUER":        "https://idp.example.com/application/o/nabu/",
		"NABU_OIDC_CLIENT_ID":     "nabu-client",
		"NABU_OIDC_CLIENT_SECRET": "secret",
	})
	for key, value := range overrides {
		env[key] = value
	}
	return env
}

func TestLoadReadsTheOIDCSettingsAndDerivesTheLinks(t *testing.T) {
	cfg, err := load(oidcEnv(nil))
	require.NoError(t, err)

	assert.Equal(t, OIDC{
		Issuer:       "https://idp.example.com/application/o/nabu/",
		ClientID:     "nabu-client",
		ClientSecret: "secret",
		Scopes:       []string{"openid", "profile", "email", "groups"},
		GroupsClaim:  []string{"groups"},
		RedirectURL:  "https://nabu.example.com/v1/auth/oidc/callback",
	}, cfg.OIDC)
	assert.Equal(t, "https://nabu.example.com/v1/auth/oidc/start", cfg.Auth.SignInURL)
	assert.Equal(t, "https://nabu.example.com/v1/auth/oidc/sign-out", cfg.Auth.SignOutURL)
	assert.Equal(t, "single sign-on", cfg.Auth.ProviderName)
	assert.Equal(t, Proxy{}, cfg.Proxy)
}

func TestLoadTakesAPublicOIDCClient(t *testing.T) {
	cfg, err := load(oidcEnv(map[string]string{"NABU_OIDC_CLIENT_SECRET": ""}))

	require.NoError(t, err)
	assert.Empty(t, cfg.OIDC.ClientSecret)
}

func TestTheAccessTokenTypesBelongToTheStandardProfile(t *testing.T) {
	standard := map[string]string{"NABU_AUTH_PROFILE": "standard", "NABU_OIDC_ACCESS_TOKEN_TYPES": "at+jwt, JWT"}

	unset, err := load(oidcEnv(nil))
	require.NoError(t, err)
	listed, err := load(oidcEnv(standard))
	require.NoError(t, err)
	_, underIsis := load(oidcEnv(map[string]string{"NABU_OIDC_ACCESS_TOKEN_TYPES": "JWT"}))
	standard["NABU_OIDC_ACCESS_TOKEN_TYPES"] = "at+jwt,"
	_, blank := load(oidcEnv(standard))

	assert.Nil(t, unset.OIDC.AccessTokenTypes)
	assert.Equal(t, []string{"at+jwt", "JWT"}, listed.OIDC.AccessTokenTypes)
	require.ErrorContains(t, underIsis, "NABU_OIDC_ACCESS_TOKEN_TYPES")
	require.ErrorContains(t, blank, "NABU_OIDC_ACCESS_TOKEN_TYPES")
}

func TestLoadTakesCustomOIDCSettings(t *testing.T) {
	cfg, err := load(oidcEnv(map[string]string{
		"NABU_AUTH_PROFILE":       "standard",
		"NABU_OIDC_SCOPES":        "openid,email",
		"NABU_OIDC_GROUPS_CLAIM":  "roles",
		"NABU_OIDC_PROVIDER_NAME": "Acme",
	}))
	require.NoError(t, err)

	assert.Equal(t, []string{"openid", "email"}, cfg.OIDC.Scopes)
	assert.Equal(t, []string{"roles"}, cfg.OIDC.GroupsClaim)
	assert.Equal(t, "Acme", cfg.Auth.ProviderName)
}

func TestLoadRefusesIncompleteOIDCSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"no issuer":                     {"NABU_OIDC_ISSUER": ""},
		"a relative issuer":             {"NABU_OIDC_ISSUER": "idp"},
		"no client id":                  {"NABU_OIDC_CLIENT_ID": ""},
		"a groups path under isis":      {"NABU_OIDC_GROUPS_CLAIM": "roles"},
		"scopes without openid":         {"NABU_OIDC_SCOPES": "email profile"},
		"a session age below a minute":  {"NABU_OIDC_SESSION_MAX_AGE": "30s"},
		"a session age past the cookie": {"NABU_OIDC_SESSION_MAX_AGE": "800h"},
	}

	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(oidcEnv(overrides))

			require.Error(t, err)
		})
	}
}

func TestLoadTiesOIDCSessionsToTheIssuerAndABoundedAge(t *testing.T) {
	defaults, err := load(oidcEnv(nil))
	require.NoError(t, err)
	custom, err := load(oidcEnv(map[string]string{"NABU_OIDC_SESSION_MAX_AGE": "2h"}))
	require.NoError(t, err)

	assert.Equal(t, "https://idp.example.com/application/o/nabu/", defaults.Auth.ExternalIssuer)
	assert.Equal(t, 12*time.Hour, defaults.Auth.SessionMaxAge)
	assert.Equal(t, 2*time.Hour, custom.Auth.SessionMaxAge)
}

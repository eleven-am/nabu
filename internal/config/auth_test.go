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
		"NABU_AUTH_MODE":              "proxy",
		"NABU_PROXY_ASSERTION_HEADER": "X-Assertion",
		"NABU_PROXY_ISSUER":           "https://idp.example.com/application/o/nabu/",
		"NABU_TRUSTED_PROXIES":        "10.0.0.0/8",
	})
	for key, value := range overrides {
		env[key] = value
	}
	return env
}

func TestLoadDefaultsToBuiltinAuthentication(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)

	assert.Equal(t, Auth{Mode: AuthBuiltin, ReadScope: "nabu:read", WriteScope: "nabu:write"}, cfg.Auth)
	assert.Equal(t, Proxy{}, cfg.Proxy)
}

func TestLoadReadsTheProxySettings(t *testing.T) {
	cfg, err := load(proxyEnv(map[string]string{
		"NABU_AUTH_ADMIN_GROUP":           " nabu-admins ",
		"NABU_AUTH_REQUIRED_GROUP":        "nabu-users",
		"NABU_PROXY_SIGN_OUT_URL":         "https://idp.example.com/sign-out?next=/",
		"NABU_PROXY_AUTHORIZATION_SERVER": "https://idp.example.com/",
	}))
	require.NoError(t, err)

	assert.Equal(t, Auth{Mode: AuthProxy, AdminGroup: "nabu-admins", RequiredGroup: "nabu-users", ReadScope: "nabu:read", WriteScope: "nabu:write", SignOutURL: "https://idp.example.com/sign-out?next=/"}, cfg.Auth)
	assert.Equal(t, Proxy{
		AssertionHeader:     "X-Assertion",
		Issuer:              "https://idp.example.com/application/o/nabu/",
		Audience:            "https://nabu.example.com",
		EmailClaim:          "email",
		NameClaim:           "name",
		GroupsClaim:         "groups",
		ScopeClaim:          "scope",
		AuthorizationServer: "https://idp.example.com",
		SocketLifetime:      10 * time.Minute,
	}, cfg.Proxy)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, cfg.TrustedProxies)
}

func TestLoadTakesCustomProxyClaimsAndLifetime(t *testing.T) {
	cfg, err := load(proxyEnv(map[string]string{
		"NABU_PROXY_AUDIENCE":        "nabu-app",
		"NABU_PROXY_TOKEN_TYPE":      "at+jwt",
		"NABU_PROXY_EMAIL_CLAIM":     "mail",
		"NABU_PROXY_NAME_CLAIM":      "display",
		"NABU_PROXY_GROUPS_CLAIM":    "roles",
		"NABU_PROXY_SCOPE_CLAIM":     "scp",
		"NABU_PROXY_SOCKET_LIFETIME": "3m",
		"NABU_MCP_READ_SCOPE":        "read:nabu",
		"NABU_MCP_WRITE_SCOPE":       "write:nabu",
	}))
	require.NoError(t, err)

	assert.Equal(t, "nabu-app", cfg.Proxy.Audience)
	assert.Equal(t, "at+jwt", cfg.Proxy.TokenType)
	assert.Equal(t, []string{"mail", "display", "roles", "scp"}, []string{cfg.Proxy.EmailClaim, cfg.Proxy.NameClaim, cfg.Proxy.GroupsClaim, cfg.Proxy.ScopeClaim})
	assert.Equal(t, 3*time.Minute, cfg.Proxy.SocketLifetime)
	assert.Equal(t, "read:nabu", cfg.Auth.ReadScope)
	assert.Equal(t, "write:nabu", cfg.Auth.WriteScope)
}

func TestLoadRefusesIncompleteProxySettings(t *testing.T) {
	cases := map[string]map[string]string{
		"no assertion header":     {"NABU_PROXY_ASSERTION_HEADER": ""},
		"no issuer":               {"NABU_PROXY_ISSUER": ""},
		"a relative issuer":       {"NABU_PROXY_ISSUER": "idp"},
		"no trusted proxies":      {"NABU_TRUSTED_PROXIES": ""},
		"a bad sign out url":      {"NABU_PROXY_SIGN_OUT_URL": "sign-out"},
		"a bad authorization url": {"NABU_PROXY_AUTHORIZATION_SERVER": "as"},
		"a tiny socket lifetime":  {"NABU_PROXY_SOCKET_LIFETIME": "1s"},
		"an unknown mode":         {"NABU_AUTH_MODE": "saml"},
	}

	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(proxyEnv(overrides))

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
		GroupsClaim:  "groups",
		RedirectURL:  "https://nabu.example.com/v1/auth/oidc/callback",
	}, cfg.OIDC)
	assert.Equal(t, "https://nabu.example.com/v1/auth/oidc/start", cfg.Auth.SignInURL)
	assert.Equal(t, "https://nabu.example.com/v1/auth/oidc/sign-out", cfg.Auth.SignOutURL)
	assert.Equal(t, "single sign-on", cfg.Auth.ProviderName)
	assert.Equal(t, Proxy{}, cfg.Proxy)
}

func TestLoadTakesCustomOIDCSettingsAndAllowsAPublicClient(t *testing.T) {
	cfg, err := load(oidcEnv(map[string]string{
		"NABU_OIDC_CLIENT_SECRET": "",
		"NABU_OIDC_SCOPES":        "openid,email",
		"NABU_OIDC_GROUPS_CLAIM":  "roles",
		"NABU_OIDC_PROVIDER_NAME": "Acme",
	}))
	require.NoError(t, err)

	assert.Empty(t, cfg.OIDC.ClientSecret)
	assert.Equal(t, []string{"openid", "email"}, cfg.OIDC.Scopes)
	assert.Equal(t, "roles", cfg.OIDC.GroupsClaim)
	assert.Equal(t, "Acme", cfg.Auth.ProviderName)
}

func TestLoadRefusesIncompleteOIDCSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"no issuer":                     {"NABU_OIDC_ISSUER": ""},
		"a relative issuer":             {"NABU_OIDC_ISSUER": "idp"},
		"no client id":                  {"NABU_OIDC_CLIENT_ID": ""},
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

func TestTheScopeClaimDefaultsButMayBeExplicitlyEmpty(t *testing.T) {
	unset, err := load(proxyEnv(nil))
	require.NoError(t, err)
	empty, err := load(proxyEnv(map[string]string{"NABU_PROXY_SCOPE_CLAIM": ""}))
	require.NoError(t, err)
	named, err := load(proxyEnv(map[string]string{"NABU_PROXY_SCOPE_CLAIM": "scp"}))
	require.NoError(t, err)

	assert.Equal(t, "scope", unset.Proxy.ScopeClaim)
	assert.Empty(t, empty.Proxy.ScopeClaim)
	assert.Equal(t, "scp", named.Proxy.ScopeClaim)
}

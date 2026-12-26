package config

import (
	"encoding/base64"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var validSecretKey = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))

func validEnv() map[string]string {
	return map[string]string{
		"NABU_SECRET_KEY": validSecretKey,
		"NABU_PUBLIC_URL": "https://nabu.example.com",
	}
}

func load(env map[string]string) (Config, error) {
	return LoadFrom(func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	})
}

func withEnv(overrides map[string]string) map[string]string {
	env := validEnv()
	for key, value := range overrides {
		env[key] = value
	}
	return env
}

func TestLoadAppliesDefaults(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)

	assert.Equal(t, 8080, cfg.Port)
	assert.Equal(t, SQLiteLocal, cfg.SQLiteProfile)
	assert.Equal(t, "info", cfg.LogLevel)
	assert.Equal(t, "/data/nabu.db", cfg.DatabasePath)
	assert.Equal(t, time.Hour, cfg.JWTExpiry)
	assert.Equal(t, "https://api.enablebanking.com", cfg.EnableBankingBaseURL)
	assert.Equal(t, "https://api.enablebanking.com", cfg.EnableBankingCatalogueBaseURL)
	assert.Equal(t, "/app/golem", cfg.GolemBin)
	assert.Equal(t, 6*time.Hour, cfg.SyncInterval)
	assert.Equal(t, 7*24*time.Hour, cfg.ConsentWarnWindow)
	assert.False(t, cfg.NotificationsEnabled())
	assert.Equal(t, []byte(strings.Repeat("k", 32)), cfg.SecretKey)
	assert.Equal(t, time.UTC, cfg.Zone)
}

func TestLoadTakesTheApplicationZoneFromTZ(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"TZ": "Europe/Paris"}))
	require.NoError(t, err)

	assert.Equal(t, "Europe/Paris", cfg.Zone.String())
}

func TestLoadAcceptsTheColonFormOfTZ(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"TZ": ":Europe/Paris"}))
	require.NoError(t, err)

	assert.Equal(t, "Europe/Paris", cfg.Zone.String())
}

func TestLoadReadsOverrides(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{
		"NABU_PORT":                         "9090",
		"NABU_LOG_LEVEL":                    "debug",
		"NABU_DATABASE_PATH":                "/tmp/x.db",
		"NABU_JWT_EXPIRY":                   "30m",
		"ENABLE_BANKING_BASE_URL":           "http://127.0.0.1:9000/",
		"ENABLE_BANKING_CATALOGUE_BASE_URL": "http://127.0.0.1:9001/",
		"NABU_GOLEM_BIN":                    "/bin/golem",
		"SYNC_INTERVAL":                     "2h",
		"CONSENT_WARN_DAYS":                 "14",
		"PUSHOVER_USER_KEY":                 "user",
		"PUSHOVER_API_TOKEN":                "token",
	}))
	require.NoError(t, err)

	assert.Equal(t, 9090, cfg.Port)
	assert.Equal(t, "debug", cfg.LogLevel)
	assert.Equal(t, "/tmp/x.db", cfg.DatabasePath)
	assert.Equal(t, 30*time.Minute, cfg.JWTExpiry)
	assert.Equal(t, "http://127.0.0.1:9000", cfg.EnableBankingBaseURL)
	assert.Equal(t, "http://127.0.0.1:9001", cfg.EnableBankingCatalogueBaseURL)
	assert.Equal(t, "/bin/golem", cfg.GolemBin)
	assert.Equal(t, 2*time.Hour, cfg.SyncInterval)
	assert.Equal(t, 14*24*time.Hour, cfg.ConsentWarnWindow)
	assert.True(t, cfg.NotificationsEnabled())
}

func TestLoadDefaultsBankCatalogueToBankingEndpoint(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"ENABLE_BANKING_BASE_URL": "http://127.0.0.1:9000/"}))
	require.NoError(t, err)

	assert.Equal(t, "http://127.0.0.1:9000", cfg.EnableBankingCatalogueBaseURL)
}

func TestLoadRequiresMandatoryVariables(t *testing.T) {
	for _, key := range []string{"NABU_SECRET_KEY", "NABU_PUBLIC_URL"} {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			delete(env, key)

			_, err := load(env)

			require.Error(t, err)
			assert.Contains(t, err.Error(), key+": is required")
		})
	}
}

func TestLoadTreatsEmptyRequiredVariableAsMissing(t *testing.T) {
	_, err := load(withEnv(map[string]string{"NABU_SECRET_KEY": ""}))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "NABU_SECRET_KEY: is required")
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := map[string]map[string]string{
		"port not a number":       {"NABU_PORT": "abc"},
		"port zero":               {"NABU_PORT": "0"},
		"port too large":          {"NABU_PORT": "70000"},
		"unknown sqlite profile":  {"NABU_SQLITE_PROFILE": "nfs"},
		"unknown log level":       {"NABU_LOG_LEVEL": "trace"},
		"jwt expiry malformed":    {"NABU_JWT_EXPIRY": "soon"},
		"jwt expiry negative":     {"NABU_JWT_EXPIRY": "-1h"},
		"jwt expiry past cookie":  {"NABU_JWT_EXPIRY": "721h"},
		"sync interval malformed": {"SYNC_INTERVAL": "often"},
		"sync interval below 1h":  {"SYNC_INTERVAL": "30m"},
		"consent days zero":       {"CONSENT_WARN_DAYS": "0"},
		"consent days over 60":    {"CONSENT_WARN_DAYS": "61"},
		"consent days malformed":  {"CONSENT_WARN_DAYS": "week"},
		"eb url relative":         {"ENABLE_BANKING_BASE_URL": "api.enablebanking.com"},
		"eb url wrong scheme":     {"ENABLE_BANKING_BASE_URL": "ftp://example.com"},
		"eb catalogue relative":   {"ENABLE_BANKING_CATALOGUE_BASE_URL": "api.enablebanking.com"},
		"eb catalogue scheme":     {"ENABLE_BANKING_CATALOGUE_BASE_URL": "ftp://example.com"},
		"public url relative":     {"NABU_PUBLIC_URL": "nabu.example.com"},
		"public url http remote":  {"NABU_PUBLIC_URL": "http://nabu.example.com"},
		"public url with query":   {"NABU_PUBLIC_URL": "https://nabu.example.com?x=1"},
		"unknown time zone":       {"TZ": "Mars/Olympus"},
	}
	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(withEnv(overrides))
			require.Error(t, err)
		})
	}
}

func TestLoadNamesTheOffendingVariable(t *testing.T) {
	_, err := load(withEnv(map[string]string{"SYNC_INTERVAL": "30m"}))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "SYNC_INTERVAL")
}

func TestLoadAllowsHTTPPublicURLOnLoopback(t *testing.T) {
	for _, host := range []string{"http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		cfg, err := load(withEnv(map[string]string{"NABU_PUBLIC_URL": host}))
		require.NoError(t, err, host)
		assert.Equal(t, host, cfg.Endpoints.Issuer)
	}
}

func TestLoadRequiresPushoverPairTogether(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"user only":  {"PUSHOVER_USER_KEY": "user"},
		"token only": {"PUSHOVER_API_TOKEN": "token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(withEnv(env))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "PUSHOVER_USER_KEY/PUSHOVER_API_TOKEN")
		})
	}

	cfg, err := load(withEnv(map[string]string{"PUSHOVER_USER_KEY": "user", "PUSHOVER_API_TOKEN": "token"}))
	require.NoError(t, err)
	assert.Equal(t, "user", cfg.PushoverUserKey)
	assert.Equal(t, "token", cfg.PushoverAPIToken)
}

func TestLoadValidatesSecretKey(t *testing.T) {
	cases := map[string]string{
		"not base64": "!!!not-base64!!!",
		"too short":  base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 31))),
		"too long":   base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 33))),
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(withEnv(map[string]string{"NABU_SECRET_KEY": value}))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "NABU_SECRET_KEY")
		})
	}
}

func TestLoadDerivesURLsFromPublicURL(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_PUBLIC_URL": "https://nabu.example.com/"}))
	require.NoError(t, err)

	assert.Equal(t, Endpoints{
		Issuer:        "https://nabu.example.com",
		Origin:        "https://nabu.example.com",
		MCPResource:   "https://nabu.example.com/mcp",
		MCPMetadata:   "https://nabu.example.com/.well-known/oauth-protected-resource/mcp",
		BankRedirect:  "https://nabu.example.com/v1/auth/callback",
		OIDCStart:     "https://nabu.example.com/v1/auth/oidc/start",
		OIDCCallback:  "https://nabu.example.com/v1/auth/oidc/callback",
		OIDCSignOut:   "https://nabu.example.com/v1/auth/oidc/sign-out",
		SessionCookie: SessionCookie{Name: "__Host-nabu_session", Secure: true},
	}, cfg.Endpoints)
}

func TestLoadRemovesTheTrailingSlashFromAPublicPath(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_PUBLIC_URL": "https://nabu.example.com/finance/"}))
	require.NoError(t, err)
	assert.Equal(t, "https://nabu.example.com/finance", cfg.Endpoints.Issuer)
	assert.Equal(t, "https://nabu.example.com", cfg.Endpoints.Origin)
}

func TestLoadReportsAllErrorsTogether(t *testing.T) {
	_, err := load(map[string]string{
		"NABU_PORT":         "0",
		"SYNC_INTERVAL":     "1m",
		"CONSENT_WARN_DAYS": "100",
		"PUSHOVER_USER_KEY": "user",
	})

	require.Error(t, err)
	for _, key := range []string{
		"NABU_PORT", "SYNC_INTERVAL", "CONSENT_WARN_DAYS", "PUSHOVER_USER_KEY/PUSHOVER_API_TOKEN",
		"NABU_SECRET_KEY", "NABU_PUBLIC_URL",
	} {
		assert.Contains(t, err.Error(), key)
	}
}

func TestLoadIgnoresRemovedVariables(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{
		"DB_HOST":                     "db",
		"SYNC_CRON":                   "bad cron",
		"ENABLE_BANKING_REDIRECT_URL": "https://elsewhere.example.com/cb",
		"NABU_JWT_SECRET":             "short",
	}))
	require.NoError(t, err)
	assert.Equal(t, "https://nabu.example.com/v1/auth/callback", cfg.Endpoints.BankRedirect)
}

func TestLoadParsesTrustedProxyCIDRs(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_TRUSTED_PROXIES": "10.0.0.0/8, fd00::/8"}))
	require.NoError(t, err)

	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}, cfg.TrustedProxies)
}

func TestLoadTrustsNoProxiesByDefault(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)

	assert.Empty(t, cfg.TrustedProxies)
}

func TestLoadRejectsInvalidTrustedProxyCIDRs(t *testing.T) {
	for _, value := range []string{"10.0.0.1", "10.0.0.0/33", "10.0.0.0/8,nope", "10.0.0.0/8,"} {
		_, err := load(withEnv(map[string]string{"NABU_TRUSTED_PROXIES": value}))

		require.Error(t, err, value)
		assert.Contains(t, err.Error(), "NABU_TRUSTED_PROXIES")
	}
}

func TestLoadReadsTheNetworksPublicAddressForPresentUsers(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_PSU_PUBLIC_ADDRESS": " 8.8.8.8 "}))
	require.NoError(t, err)

	assert.Equal(t, netip.MustParseAddr("8.8.8.8"), cfg.PSUPublicAddress)
}

func TestLoadLeavesTheNetworksPublicAddressUnsetByDefault(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)

	assert.False(t, cfg.PSUPublicAddress.IsValid())
}

func TestLoadRejectsANetworksPublicAddressThatIsNotPublic(t *testing.T) {
	for _, value := range []string{"192.168.1.10", "10.0.0.1", "127.0.0.1", "nope", "203.0.113.0/24", "203.0.113.50", "64:ff9b::a00:1"} {
		_, err := load(withEnv(map[string]string{"NABU_PSU_PUBLIC_ADDRESS": value}))

		require.Error(t, err, value)
		assert.Contains(t, err.Error(), "NABU_PSU_PUBLIC_ADDRESS")
	}
}

func TestLoadDetectsTheNetworksPublicAddressUnlessTurnedOff(t *testing.T) {
	cfg, err := load(validEnv())
	require.NoError(t, err)
	assert.True(t, cfg.PSUDetectAddress)

	cfg, err = load(withEnv(map[string]string{"NABU_PSU_DETECT_ADDRESS": "false"}))
	require.NoError(t, err)
	assert.False(t, cfg.PSUDetectAddress)

	_, err = load(withEnv(map[string]string{"NABU_PSU_DETECT_ADDRESS": "maybe"}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "NABU_PSU_DETECT_ADDRESS")
}

func TestLoadAcceptsAJWTExpiryUpToTheSessionCookieLifetime(t *testing.T) {
	cfg, err := load(withEnv(map[string]string{"NABU_JWT_EXPIRY": SessionCookieLifetime.String()}))

	require.NoError(t, err)
	require.Equal(t, SessionCookieLifetime, cfg.JWTExpiry)
}

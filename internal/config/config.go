package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
)

// MinSyncInterval is the shortest allowed interval between bank syncs.
const MinSyncInterval = time.Hour

const (
	secretKeyBytes     = 32
	minConsentWarnDays = 1
	maxConsentWarnDays = 60
	maxPort            = 65535
)

var logLevels = []string{"debug", "info", "warn", "error"}

// SQLiteProfile names how the SQLite database is opened for the storage it sits on.
type SQLiteProfile string

const (
	// SQLiteLocal, SQLiteNetwork and SQLiteNetworkWAL are the supported SQLiteProfile
	// values: a local disk, a network filesystem, and a network filesystem with
	// write-ahead logging.
	SQLiteLocal      SQLiteProfile = "local"
	SQLiteNetwork    SQLiteProfile = "network"
	SQLiteNetworkWAL SQLiteProfile = "network-wal"
)

var sqliteProfiles = []string{string(SQLiteLocal), string(SQLiteNetwork), string(SQLiteNetworkWAL)}

// Config is the validated configuration of one nabu process, read from the
// environment by Load or LoadFrom.
type Config struct {
	Port          int
	LogLevel      string
	DatabasePath  string
	SQLiteProfile SQLiteProfile

	JWTExpiry time.Duration
	SecretKey []byte

	Endpoints                     Endpoints
	EnableBankingBaseURL          string
	EnableBankingCatalogueBaseURL string

	GolemBin string

	Auth             Auth
	Proxy            Proxy
	OIDC             OIDC
	TrustedProxies   []netip.Prefix
	PSUPublicAddress netip.Addr
	PSUDetectAddress bool

	PushoverUserKey  string
	PushoverAPIToken string

	SyncInterval      time.Duration
	ConsentWarnWindow time.Duration

	Zone *time.Location
}

// NotificationsEnabled reports whether Pushover notifications are configured.
func (c Config) NotificationsEnabled() bool {
	return c.PushoverUserKey != ""
}

// Lookup resolves a configuration key to its value and reports whether it is set.
// os.LookupEnv is the production Lookup.
type Lookup func(key string) (string, bool)

// Load reads the configuration from the process environment. See LoadFrom.
func Load() (Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LoadFrom reads and validates the configuration through lookup, filling defaults for
// unset optional keys. It checks every key and returns all problems together as one
// joined error naming each offending key; the Config is then the zero value.
func LoadFrom(lookup Lookup) (Config, error) {
	r := reader{lookup: lookup}
	bankingBaseURL := r.absoluteURL("ENABLE_BANKING_BASE_URL", "https://api.enablebanking.com")
	bankingCatalogueBaseURL := r.absoluteURL("ENABLE_BANKING_CATALOGUE_BASE_URL", bankingBaseURL)

	cfg := Config{
		Port:                          r.port("NABU_PORT", 8080),
		LogLevel:                      r.oneOf("NABU_LOG_LEVEL", "info", logLevels),
		SQLiteProfile:                 SQLiteProfile(r.oneOf("NABU_SQLITE_PROFILE", string(SQLiteLocal), sqliteProfiles)),
		DatabasePath:                  r.text("NABU_DATABASE_PATH", "/data/nabu.db"),
		JWTExpiry:                     r.durationWithin("NABU_JWT_EXPIRY", time.Hour, time.Second, SessionCookieLifetime),
		SecretKey:                     r.secretKey("NABU_SECRET_KEY"),
		EnableBankingBaseURL:          bankingBaseURL,
		EnableBankingCatalogueBaseURL: bankingCatalogueBaseURL,
		GolemBin:                      r.text("NABU_GOLEM_BIN", "/app/golem"),
		SyncInterval:                  r.duration("SYNC_INTERVAL", 6*time.Hour, MinSyncInterval),
		TrustedProxies:                r.cidrList("NABU_TRUSTED_PROXIES"),
		PSUPublicAddress:              r.publicAddress("NABU_PSU_PUBLIC_ADDRESS"),
		PSUDetectAddress:              r.oneOf("NABU_PSU_DETECT_ADDRESS", "true", []string{"true", "false"}) == "true",
		Zone:                          r.zone("TZ"),
	}

	cfg.PushoverUserKey, cfg.PushoverAPIToken = r.pushover("PUSHOVER_USER_KEY", "PUSHOVER_API_TOKEN")
	cfg.ConsentWarnWindow = r.consentWarnWindow("CONSENT_WARN_DAYS", 7)

	if publicURL, ok := r.publicURL("NABU_PUBLIC_URL"); ok {
		cfg.Endpoints = NewEndpoints(publicURL)
	}
	cfg.Auth = r.auth()
	switch cfg.Auth.Mode {
	case AuthProxy:
		cfg.Proxy = r.proxy(cfg.Auth.Profile, cfg.Endpoints.Origin, cfg.TrustedProxies)
		cfg.Auth.SignOutURL = r.link(proxySignOutURLKey)
	case AuthOIDC:
		cfg.OIDC = r.oidc(cfg.Auth.Profile, cfg.Endpoints)
		cfg.Auth.SignInURL = cfg.Endpoints.OIDCStart
		cfg.Auth.SignOutURL = cfg.Endpoints.OIDCSignOut
		cfg.Auth.ProviderName = r.text(oidcProviderNameKey, defaultOIDCProviderName)
		cfg.Auth.ExternalIssuer = cfg.OIDC.Issuer
		cfg.Auth.SessionMaxAge = r.durationWithin(oidcSessionMaxKey, defaultOIDCSessionMax, minOIDCSessionMax, SessionCookieLifetime)
	}

	if err := errors.Join(r.errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

type reader struct {
	lookup Lookup
	errs   []error
}

func (r *reader) fail(key, format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, args...)))
}

func (r *reader) raw(key string) (string, bool) {
	value, ok := r.lookup(key)
	if !ok || value == "" {
		return "", false
	}
	return value, true
}

func (r *reader) required(key string) (string, bool) {
	value, ok := r.raw(key)
	if !ok {
		r.fail(key, "is required")
	}
	return value, ok
}

func (r *reader) text(key, fallback string) string {
	if value, ok := r.raw(key); ok {
		return value
	}
	return fallback
}

func (r *reader) integer(key string, fallback, minValue, maxValue int) int {
	value, ok := r.raw(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minValue || parsed > maxValue {
		r.fail(key, "must be an integer between %d and %d, got %q", minValue, maxValue, value)
		return fallback
	}
	return parsed
}

func (r *reader) port(key string, fallback int) int {
	return r.integer(key, fallback, 1, maxPort)
}

func (r *reader) duration(key string, fallback, minValue time.Duration) time.Duration {
	value, ok := r.raw(key)
	if !ok {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < minValue || parsed <= 0 {
		r.fail(key, "must be a duration of at least %s, got %q", minValue, value)
		return fallback
	}
	return parsed
}

func (r *reader) durationWithin(key string, fallback, minValue, maxValue time.Duration) time.Duration {
	parsed := r.duration(key, fallback, minValue)
	if parsed > maxValue {
		r.fail(key, "must be at most %s, got %s", maxValue, parsed)
		return fallback
	}
	return parsed
}

func (r *reader) zone(key string) *time.Location {
	name, ok := r.raw(key)
	if !ok {
		return time.UTC
	}
	zone, err := time.LoadLocation(strings.TrimPrefix(name, ":"))
	if err != nil {
		r.fail(key, "must name an IANA time zone: %v", err)
		return time.UTC
	}
	return zone
}

func (r *reader) oneOf(key, fallback string, allowed []string) string {
	value := r.text(key, fallback)
	if slices.Contains(allowed, value) {
		return value
	}
	r.fail(key, "must be one of %s, got %q", strings.Join(allowed, ", "), value)
	return fallback
}

func (r *reader) cidrList(key string) []netip.Prefix {
	value, ok := r.raw(key)
	if !ok {
		return nil
	}
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(value, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil {
			r.fail(key, "must be a comma-separated list of CIDRs, got %q", entry)
			return nil
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

func (r *reader) publicAddress(key string) netip.Addr {
	value, ok := r.raw(key)
	if !ok {
		return netip.Addr{}
	}
	address, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil || !netaddr.IsPublic(address) {
		r.fail(key, "must be a public IP address, got %q", value)
		return netip.Addr{}
	}
	return address
}

func (r *reader) secretKey(key string) []byte {
	value, ok := r.required(key)
	if !ok {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		r.fail(key, "must be standard base64")
		return nil
	}
	if len(decoded) != secretKeyBytes {
		r.fail(key, "must decode to exactly %d bytes, got %d", secretKeyBytes, len(decoded))
		return nil
	}
	return decoded
}

func (r *reader) absoluteURL(key, fallback string) string {
	value := r.text(key, fallback)
	if _, err := parseAbsoluteURL(value); err != nil {
		r.fail(key, "%v", err)
		return fallback
	}
	return strings.TrimRight(value, "/")
}

func (r *reader) publicURL(key string) (string, bool) {
	value, ok := r.required(key)
	if !ok {
		return "", false
	}
	parsed, err := parseAbsoluteURL(value)
	if err != nil {
		r.fail(key, "%v", err)
		return "", false
	}
	if parsed.Scheme != "https" && !isLoopback(parsed.Hostname()) {
		r.fail(key, "must use https unless the host is loopback, got %q", value)
		return "", false
	}
	return strings.TrimRight(value, "/"), true
}

func (r *reader) pushover(userKey, apiToken string) (string, string) {
	user, hasUser := r.raw(userKey)
	token, hasToken := r.raw(apiToken)
	if hasUser != hasToken {
		r.fail(userKey+"/"+apiToken, "must be set together or both left empty")
	}
	return user, token
}

func (r *reader) consentWarnWindow(key string, fallbackDays int) time.Duration {
	days := r.integer(key, fallbackDays, minConsentWarnDays, maxConsentWarnDays)
	return time.Duration(days) * 24 * time.Hour
}

func parseAbsoluteURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("must be an absolute http(s) URL, got %q", value)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("must not contain a query or fragment, got %q", value)
	}
	return parsed, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

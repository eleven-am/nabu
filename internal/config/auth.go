package config

import (
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

type AuthMode string

const (
	AuthBuiltin AuthMode = "builtin"
	AuthOIDC    AuthMode = "oidc"
	AuthProxy   AuthMode = "proxy"
)

var authModes = []string{string(AuthBuiltin), string(AuthOIDC), string(AuthProxy)}

const (
	defaultReadScope    = "nabu:read"
	defaultWriteScope   = "nabu:write"
	defaultSocketLife   = 10 * time.Minute
	minSocketLife       = time.Minute
	defaultEmailClaim   = "email"
	defaultNameClaim    = "name"
	defaultGroupsClaim  = "groups"
	defaultScopeClaim   = "scope"
	trustedProxiesKey   = "NABU_TRUSTED_PROXIES"
	proxyIssuerKey      = "NABU_PROXY_ISSUER"
	proxyAssertionKey   = "NABU_PROXY_ASSERTION_HEADER"
	proxySignOutURLKey  = "NABU_PROXY_SIGN_OUT_URL"
	proxyAuthServerKey  = "NABU_PROXY_AUTHORIZATION_SERVER"
	proxyAudienceKey    = "NABU_PROXY_AUDIENCE"
	proxySocketLifeKey  = "NABU_PROXY_SOCKET_LIFETIME"
	proxyTokenTypeKey   = "NABU_PROXY_TOKEN_TYPE"
	proxyEmailClaimKey  = "NABU_PROXY_EMAIL_CLAIM"
	proxyNameClaimKey   = "NABU_PROXY_NAME_CLAIM"
	proxyGroupsClaimKey = "NABU_PROXY_GROUPS_CLAIM"
	proxyScopeClaimKey  = "NABU_PROXY_SCOPE_CLAIM"

	oidcIssuerKey       = "NABU_OIDC_ISSUER"
	oidcClientIDKey     = "NABU_OIDC_CLIENT_ID"
	oidcClientSecretKey = "NABU_OIDC_CLIENT_SECRET"
	oidcScopesKey       = "NABU_OIDC_SCOPES"
	oidcGroupsClaimKey  = "NABU_OIDC_GROUPS_CLAIM"
	oidcProviderNameKey = "NABU_OIDC_PROVIDER_NAME"
	oidcSessionMaxKey   = "NABU_OIDC_SESSION_MAX_AGE"

	defaultOIDCScopes       = "openid profile email groups"
	defaultOIDCProviderName = "single sign-on"
	defaultOIDCSessionMax   = 12 * time.Hour
	minOIDCSessionMax       = time.Minute
	openIDScope             = "openid"
)

type Auth struct {
	Mode          AuthMode
	AdminGroup    string
	RequiredGroup string
	ReadScope     string
	WriteScope    string
	SignInURL     string
	SignOutURL    string
	ProviderName  string

	ExternalIssuer string
	SessionMaxAge  time.Duration
}

func (a Auth) Builtin() bool {
	return a.Mode == AuthBuiltin
}

type Proxy struct {
	AssertionHeader     string
	Issuer              string
	Audience            string
	TokenType           string
	EmailClaim          string
	NameClaim           string
	GroupsClaim         string
	ScopeClaim          string
	AuthorizationServer string
	SocketLifetime      time.Duration
}

func (r *reader) auth() Auth {
	return Auth{
		Mode:          AuthMode(r.oneOf("NABU_AUTH_MODE", string(AuthBuiltin), authModes)),
		AdminGroup:    strings.TrimSpace(r.text("NABU_AUTH_ADMIN_GROUP", "")),
		RequiredGroup: strings.TrimSpace(r.text("NABU_AUTH_REQUIRED_GROUP", "")),
		ReadScope:     r.text("NABU_MCP_READ_SCOPE", defaultReadScope),
		WriteScope:    r.text("NABU_MCP_WRITE_SCOPE", defaultWriteScope),
	}
}

func (r *reader) proxy(origin string, trusted []netip.Prefix) Proxy {
	if len(trusted) == 0 {
		r.fail(trustedProxiesKey, "is required when NABU_AUTH_MODE is %s", AuthProxy)
	}
	proxy := Proxy{
		EmailClaim:     r.text(proxyEmailClaimKey, defaultEmailClaim),
		NameClaim:      r.text(proxyNameClaimKey, defaultNameClaim),
		GroupsClaim:    r.text(proxyGroupsClaimKey, defaultGroupsClaim),
		ScopeClaim:     r.explicitText(proxyScopeClaimKey, defaultScopeClaim),
		TokenType:      r.text(proxyTokenTypeKey, ""),
		SocketLifetime: r.duration(proxySocketLifeKey, defaultSocketLife, minSocketLife),
	}
	proxy.AssertionHeader, _ = r.required(proxyAssertionKey)
	proxy.Issuer = r.issuer(proxyIssuerKey)
	proxy.Audience = r.text(proxyAudienceKey, origin)
	proxy.AuthorizationServer = r.optionalURL(proxyAuthServerKey)
	return proxy
}

type OIDC struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	GroupsClaim  string
	RedirectURL  string
}

func (r *reader) oidc(endpoints Endpoints) OIDC {
	settings := OIDC{
		ClientSecret: r.text(oidcClientSecretKey, ""),
		Scopes:       r.oidcScopes(),
		GroupsClaim:  r.text(oidcGroupsClaimKey, defaultGroupsClaim),
		RedirectURL:  endpoints.OIDCCallback,
	}
	settings.Issuer = r.issuer(oidcIssuerKey)
	settings.ClientID, _ = r.required(oidcClientIDKey)
	return settings
}

func (r *reader) oidcScopes() []string {
	scopes := strings.Fields(strings.ReplaceAll(r.text(oidcScopesKey, defaultOIDCScopes), ",", " "))
	if !slices.Contains(scopes, openIDScope) {
		r.fail(oidcScopesKey, "must include %q", openIDScope)
	}
	return scopes
}

func (r *reader) issuer(key string) string {
	value, ok := r.required(key)
	if !ok {
		return ""
	}
	if _, err := parseAbsoluteURL(value); err != nil {
		r.fail(key, "%v", err)
		return ""
	}
	return value
}

func (r *reader) optionalURL(key string) string {
	value, ok := r.raw(key)
	if !ok {
		return ""
	}
	if _, err := parseAbsoluteURL(value); err != nil {
		r.fail(key, "%v", err)
		return ""
	}
	return strings.TrimRight(value, "/")
}

func (r *reader) link(key string) string {
	value, ok := r.raw(key)
	if !ok {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		r.fail(key, "must be an absolute http(s) URL, got %q", value)
		return ""
	}
	return value
}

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

type AuthProfile string

const (
	ProfileIsis     AuthProfile = "isis"
	ProfileStandard AuthProfile = "standard"
)

var authProfiles = []string{string(ProfileIsis), string(ProfileStandard)}

var removedProxyKeys = []string{"NABU_PROXY_EMAIL_CLAIM", "NABU_PROXY_NAME_CLAIM", "NABU_PROXY_SCOPE_CLAIM"}

const (
	defaultReadScope    = "nabu:read"
	defaultWriteScope   = "nabu:write"
	defaultSocketLife   = 10 * time.Minute
	minSocketLife       = time.Minute
	defaultGroupsClaim  = "groups"
	groupsPathSeparator = "."
	defaultTokenType    = "JWT"
	isisAssertionHeader = "X-Isis-Assertion"
	isisAssertionType   = "isis-assertion+jwt"
	authProfileKey      = "NABU_AUTH_PROFILE"
	trustedProxiesKey   = "NABU_TRUSTED_PROXIES"
	proxyIssuerKey      = "NABU_PROXY_ISSUER"
	proxyAssertionKey   = "NABU_PROXY_ASSERTION_HEADER"
	proxySignOutURLKey  = "NABU_PROXY_SIGN_OUT_URL"
	proxyAuthServerKey  = "NABU_PROXY_AUTHORIZATION_SERVER"
	proxyAudienceKey    = "NABU_PROXY_AUDIENCE"
	proxySocketLifeKey  = "NABU_PROXY_SOCKET_LIFETIME"
	proxyTokenTypeKey   = "NABU_PROXY_TOKEN_TYPE"
	proxyGroupsClaimKey = "NABU_PROXY_GROUPS_CLAIM"

	oidcIssuerKey       = "NABU_OIDC_ISSUER"
	oidcClientIDKey     = "NABU_OIDC_CLIENT_ID"
	oidcClientSecretKey = "NABU_OIDC_CLIENT_SECRET"
	oidcScopesKey       = "NABU_OIDC_SCOPES"
	oidcGroupsClaimKey  = "NABU_OIDC_GROUPS_CLAIM"
	oidcTokenTypesKey   = "NABU_OIDC_ACCESS_TOKEN_TYPES"
	tokenTypesSeparator = ","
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
	Profile       AuthProfile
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
	GroupsClaim         []string
	AuthorizationServer string
	SocketLifetime      time.Duration
}

func (r *reader) auth() Auth {
	return Auth{
		Mode:          AuthMode(r.oneOf("NABU_AUTH_MODE", string(AuthBuiltin), authModes)),
		Profile:       AuthProfile(r.oneOf(authProfileKey, string(ProfileIsis), authProfiles)),
		AdminGroup:    strings.TrimSpace(r.text("NABU_AUTH_ADMIN_GROUP", "")),
		RequiredGroup: strings.TrimSpace(r.text("NABU_AUTH_REQUIRED_GROUP", "")),
		ReadScope:     r.text("NABU_MCP_READ_SCOPE", defaultReadScope),
		WriteScope:    r.text("NABU_MCP_WRITE_SCOPE", defaultWriteScope),
	}
}

func (r *reader) proxy(profile AuthProfile, origin string, trusted []netip.Prefix) Proxy {
	if len(trusted) == 0 {
		r.fail(trustedProxiesKey, "is required when NABU_AUTH_MODE is %s", AuthProxy)
	}
	r.refuseRemoved(removedProxyKeys)
	proxy := Proxy{
		GroupsClaim:    r.groupsPath(profile, proxyGroupsClaimKey),
		SocketLifetime: r.duration(proxySocketLifeKey, defaultSocketLife, minSocketLife),
	}
	if profile == ProfileIsis {
		proxy.AssertionHeader = r.fixedByIsis(proxyAssertionKey, isisAssertionHeader)
		proxy.TokenType = r.fixedByIsis(proxyTokenTypeKey, isisAssertionType)
	} else {
		proxy.AssertionHeader, _ = r.required(proxyAssertionKey)
		proxy.TokenType = r.text(proxyTokenTypeKey, defaultTokenType)
	}
	proxy.Issuer = r.issuer(proxyIssuerKey)
	proxy.Audience = r.text(proxyAudienceKey, origin)
	proxy.AuthorizationServer = r.optionalURL(proxyAuthServerKey)
	return proxy
}

func (r *reader) refuseRemoved(keys []string) {
	for _, key := range keys {
		if _, set := r.lookup(key); set {
			r.fail(key, "was removed, delete it: nabu now reads the standard email, name and scope claims, and a browser session without scopes has full access")
		}
	}
}

func (r *reader) fixedByIsis(key, value string) string {
	if configured, set := r.raw(key); set && !strings.EqualFold(configured, value) {
		r.fail(key, "is fixed to %q by the %s profile; delete it or set %s=%s", value, ProfileIsis, authProfileKey, ProfileStandard)
	}
	return value
}

func (r *reader) groupsPath(profile AuthProfile, key string) []string {
	if profile == ProfileIsis {
		return []string{r.fixedByIsis(key, defaultGroupsClaim)}
	}
	path := strings.Split(r.text(key, defaultGroupsClaim), groupsPathSeparator)
	if slices.Contains(path, "") {
		r.fail(key, "must be a dot-separated path of claim names")
	}
	return path
}

type OIDC struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	GroupsClaim  []string
	RedirectURL  string

	AccessTokenTypes []string
}

func (r *reader) oidc(profile AuthProfile, endpoints Endpoints) OIDC {
	settings := OIDC{
		ClientSecret: r.text(oidcClientSecretKey, ""),
		Scopes:       r.oidcScopes(),
		GroupsClaim:  r.groupsPath(profile, oidcGroupsClaimKey),
		RedirectURL:  endpoints.OIDCCallback,
	}
	settings.AccessTokenTypes = r.accessTokenTypes(profile)
	settings.Issuer = r.issuer(oidcIssuerKey)
	settings.ClientID, _ = r.required(oidcClientIDKey)
	return settings
}

func (r *reader) accessTokenTypes(profile AuthProfile) []string {
	value, set := r.raw(oidcTokenTypesKey)
	if !set {
		return nil
	}
	if profile == ProfileIsis {
		r.fail(oidcTokenTypesKey, "is fixed by the %s profile; delete it or set %s=%s", ProfileIsis, authProfileKey, ProfileStandard)
		return nil
	}
	types := strings.Split(value, tokenTypesSeparator)
	for i := range types {
		types[i] = strings.TrimSpace(types[i])
	}
	if slices.Contains(types, "") {
		r.fail(oidcTokenTypesKey, "must be a comma-separated list of token types, got %q", value)
	}
	return types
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

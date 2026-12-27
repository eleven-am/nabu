package config

import (
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// AuthMode selects how requests to nabu are authenticated.
type AuthMode string

const (
	// AuthBuiltin uses nabu's own accounts.
	AuthBuiltin AuthMode = "builtin"
	// AuthOIDC signs users in through an OpenID Connect provider.
	AuthOIDC AuthMode = "oidc"
	// AuthProxy trusts a reverse proxy that authenticates requests.
	AuthProxy AuthMode = "proxy"
)

var authModes = []string{string(AuthBuiltin), string(AuthOIDC), string(AuthProxy)}

// AuthProfile selects which family of identity provider behaviour nabu expects.
type AuthProfile string

const (
	// ProfileIsis is the isis identity provider, whose token formats and claims are fixed.
	ProfileIsis AuthProfile = "isis"
	// ProfileStandard is a standards-based provider whose formats and claims are
	// configurable.
	ProfileStandard AuthProfile = "standard"
)

var authProfiles = []string{string(ProfileIsis), string(ProfileStandard)}

var removedProxyKeys = []string{"NABU_PROXY_EMAIL_CLAIM", "NABU_PROXY_NAME_CLAIM", "NABU_PROXY_SCOPE_CLAIM"}

// IsisAssertionHeader carries the signed assertion issued by the isis gateway.
const IsisAssertionHeader = "X-Isis-Assertion"

const (
	defaultBrowserReadScope  = "nabu:browser.read"
	defaultBrowserWriteScope = "nabu:browser.write"
	defaultBrowserAdminScope = "nabu:browser.admin"
	browserAdminScopeKey     = "NABU_BROWSER_ADMIN_SCOPE"
)

const (
	defaultReadScope    = "nabu:read"
	defaultWriteScope   = "nabu:write"
	defaultSocketLife   = 10 * time.Minute
	minSocketLife       = time.Minute
	defaultGroupsClaim  = "groups"
	groupsPathSeparator = "."
	defaultTokenType    = "JWT"
	isisAssertionType   = "isis-assertion+jwt"
	authProfileKey      = "NABU_AUTH_PROFILE"
	adminGroupKey       = "NABU_AUTH_ADMIN_GROUP"
	requiredGroupKey    = "NABU_AUTH_REQUIRED_GROUP"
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

// Auth holds the authentication settings: the mode and profile, the groups that grant
// access and administration, and the scopes required for read and write access.
// The browser scopes configure entitlements for the isis proxy profile. SignOutURL
// is set in proxy and OIDC modes. SignInURL, ProviderName, ExternalIssuer and
// SessionMaxAge are specific to OIDC mode.
type Auth struct {
	Mode              AuthMode
	Profile           AuthProfile
	AdminGroup        string
	RequiredGroup     string
	ReadScope         string
	WriteScope        string
	BrowserReadScope  string
	BrowserWriteScope string
	BrowserAdminScope string
	SignInURL         string
	SignOutURL        string
	ProviderName      string

	ExternalIssuer string
	SessionMaxAge  time.Duration
}

// Builtin reports whether nabu manages its own accounts.
func (a Auth) Builtin() bool {
	return a.Mode == AuthBuiltin
}

// IsisProxy reports whether the proxy uses scope-based isis admission and roles.
func (a Auth) IsisProxy() bool {
	return a.Mode == AuthProxy && a.Profile == ProfileIsis
}

// Proxy holds the settings for AuthProxy: the header carrying the signed assertion,
// the issuer and audience it must have, its token type, the path to the groups claim,
// the authorization server advertised to clients, and how long a socket connection
// stays authenticated.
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
	auth := Auth{
		Mode:       AuthMode(r.oneOf("NABU_AUTH_MODE", string(AuthBuiltin), authModes)),
		Profile:    AuthProfile(r.oneOf(authProfileKey, string(ProfileIsis), authProfiles)),
		ReadScope:  r.text("NABU_MCP_READ_SCOPE", defaultReadScope),
		WriteScope: r.text("NABU_MCP_WRITE_SCOPE", defaultWriteScope),
	}
	if auth.IsisProxy() {
		for _, key := range []string{adminGroupKey, requiredGroupKey} {
			if _, set := r.lookup(key); set {
				r.fail(key, "remove it for the isis proxy profile; access and administration use gateway scope grants")
			}
		}
		auth.BrowserReadScope = r.text("NABU_BROWSER_READ_SCOPE", defaultBrowserReadScope)
		auth.BrowserWriteScope = r.text("NABU_BROWSER_WRITE_SCOPE", defaultBrowserWriteScope)
		auth.BrowserAdminScope = r.text(browserAdminScopeKey, defaultBrowserAdminScope)
		if strings.ContainsFunc(auth.BrowserAdminScope, unicode.IsSpace) {
			r.fail(browserAdminScopeKey, "must be a single scope name")
		}
		if slices.Contains([]string{auth.BrowserReadScope, auth.BrowserWriteScope, auth.ReadScope, auth.WriteScope}, auth.BrowserAdminScope) {
			r.fail(browserAdminScopeKey, "must differ from each browser and MCP read/write scope")
		}
	} else {
		auth.AdminGroup = strings.TrimSpace(r.text(adminGroupKey, ""))
		auth.RequiredGroup = strings.TrimSpace(r.text(requiredGroupKey, ""))
	}
	return auth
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
		proxy.AssertionHeader = r.fixedByIsis(proxyAssertionKey, IsisAssertionHeader)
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
			r.fail(key, "was removed, delete it: nabu reads the standard email, name and scope claims")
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

// OIDC holds the settings for AuthOIDC: the provider's issuer, this application's
// client credentials and redirect address, the scopes requested, the path to the groups
// claim, and the access token types accepted. An empty ClientSecret makes it a public
// client.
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

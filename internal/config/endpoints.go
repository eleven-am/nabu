package config

import (
	"strings"
	"time"
)

// Paths served by nabu, appended to the public URL to form the Endpoints, and the
// page paths of the web app. SessionCookieLifetime is the longest a browser session
// may last.
const (
	MCPPath                       = "/mcp"
	BankCallbackPath              = "/v1/auth/callback"
	OIDCStartPath                 = "/v1/auth/oidc/start"
	OIDCCallbackPath              = "/v1/auth/oidc/callback"
	OIDCSignOutPath               = "/v1/auth/oidc/sign-out"
	ProtectedResourceMetadataPath = "/.well-known/oauth-protected-resource"

	AccountsPath     = "/accounts"
	RecurringPath    = "/recurring"
	SettingsPath     = "/settings"
	ConsentPath      = "/consent"
	ConsentErrorPath = "/consent/error"

	secureSessionCookieName = "__Host-nabu_session"
	plainSessionCookieName  = "nabu_session"
	secureScheme            = "https"

	SessionCookieLifetime = 30 * 24 * time.Hour
)

// SessionCookie names the session cookie and states whether it is limited to HTTPS.
type SessionCookie struct {
	Name   string
	Secure bool
}

// Endpoints holds the public addresses derived from the configured public URL: the
// issuer and origin, the MCP resource and its metadata document, the bank and OIDC
// redirect and sign-in addresses, and the session cookie suited to the URL's scheme.
type Endpoints struct {
	Issuer        string
	Origin        string
	MCPResource   string
	MCPMetadata   string
	BankRedirect  string
	OIDCStart     string
	OIDCCallback  string
	OIDCSignOut   string
	SessionCookie SessionCookie
}

// NewEndpoints derives the Endpoints from publicURL, an absolute URL without a
// trailing slash. An https URL gets the __Host- prefixed secure session cookie; any
// other scheme gets a plain one.
func NewEndpoints(publicURL string) Endpoints {
	scheme, remainder, hasScheme := strings.Cut(publicURL, "://")
	authority, _, _ := strings.Cut(remainder, "/")
	origin := ""
	if hasScheme {
		origin = scheme + "://" + authority
	}
	return Endpoints{
		Issuer:        publicURL,
		Origin:        origin,
		MCPResource:   publicURL + MCPPath,
		MCPMetadata:   publicURL + ProtectedResourceMetadataPath + MCPPath,
		BankRedirect:  publicURL + BankCallbackPath,
		OIDCStart:     publicURL + OIDCStartPath,
		OIDCCallback:  publicURL + OIDCCallbackPath,
		OIDCSignOut:   publicURL + OIDCSignOutPath,
		SessionCookie: sessionCookieFor(scheme),
	}
}

// PublicLink returns path appended to the origin, the scheme and host of the public
// URL; any path in NABU_PUBLIC_URL is not part of the result. It reports false when
// Endpoints has no origin.
func (e Endpoints) PublicLink(path string) (string, bool) {
	if e.Origin == "" {
		return "", false
	}
	return e.Origin + path, true
}

func sessionCookieFor(scheme string) SessionCookie {
	if scheme == secureScheme {
		return SessionCookie{Name: secureSessionCookieName, Secure: true}
	}
	return SessionCookie{Name: plainSessionCookieName}
}

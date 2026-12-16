package config

import (
	"strings"
	"time"
)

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

type SessionCookie struct {
	Name   string
	Secure bool
}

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

// Package httpapi assembles nabu's HTTP surface: it mounts the GraphQL API, the
// MCP endpoint, sign-in, the bank callback, document and logo downloads, OAuth
// routes, the health probe and the embedded web UI on one ServeMux (see New), and
// owns the authentication, origin checks and rate limiting in front of them.
//
// Authentication depends on the configured mode. In built-in mode credentials are
// bearer tokens (JWT sessions, API keys) or the session cookie, and the package
// serves the session routes. In proxy mode the isis profile uses Golem Bind and
// entitlement scopes, and the standard profile verifies the gateway assertion
// through assertion.go. In OIDC mode the package runs the browser sign-in flow
// (oidc.go) and accepts JWT credentials. Requests without credentials can continue
// through the anonymous rate limit. On protected proxy routes an untrusted peer
// is refused even without a credential, with HTTP 401 for a non-upgrade request.
// The resolved principal travels in the request context (PrincipalFrom).
//
// Client addresses come from the socket, and from X-Forwarded-For only when the
// peer is a configured trusted proxy (clientaddr.go); per-client token-bucket
// limiters (limiter.go) throttle anonymous, OAuth and registration traffic.
//
// Main pieces: host.go (routing), authenticate.go (credential handling),
// assertion.go (proxy mode), oidc.go and session.go (browser sign-in),
// callback.go (bank authorisation return), documents.go and logos.go (downloads),
// ui_mount.go and host_headers.go (UI serving and security headers).
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"time"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	graphQLPath = "/graphql"
	healthPath  = "/healthz"
)

// Bucket selects the rate limiter that guards a Route.
type Bucket int

const (
	// BucketNone applies no rate limit.
	BucketNone Bucket = iota
	// BucketOAuth applies the OAuth endpoint limiter.
	BucketOAuth
	// BucketLogin applies the anonymous-traffic limiter used for login.
	BucketLogin
	// BucketRegistration applies the registration limiter.
	BucketRegistration
)

// Route is an extra route mounted on the host: a ServeMux pattern, its handler,
// the Bucket that throttles it, and whether Session applies: when set, the
// request must come from the application's own origin and goes through
// authentication with a JWT credential, which attaches the principal. A request
// with no credential still reaches the handler as anonymous, so the handler
// itself must refuse what an anonymous caller may not do.
type Route struct {
	Pattern string
	Handler http.Handler
	Bucket  Bucket
	Session bool
}

// Config holds everything New needs: the store application and its system
// caller, dependencies, the GraphQL, MCP and UI handlers, the authentication
// settings for proxy and OIDC modes, extra OAuth routes, a worker health check and
// the trusted proxy ranges.
type Config struct {
	Logger        *slog.Logger
	App           *store.App[store.Principal]
	System        store.System[store.Principal]
	Deps          store.Dependencies
	GraphQL       http.Handler
	MCP           http.Handler
	MCPApproval   http.Handler
	MCPVerifier   auth.TokenVerifier
	Assertions    RequestVerifier
	GateBinding   *golemisis.Binding[store.Principal]
	BrowserSignIn BrowserSignIn
	Proxy         config.Proxy
	OIDC          config.OIDC
	OAuth         []Route
	UI            http.Handler
	Healthy       func() bool

	BankLogoTransport http.RoundTripper
	TrustedProxies    []netip.Prefix
	NetworkAddress    NetworkAddress
}

// NetworkAddress reports the server's own network address, used as the user's
// address when a request carries no trusted client address.
type NetworkAddress interface {
	Address() netip.Addr
}

// host holds the shared state of the handlers New builds: the store, the
// client-address resolver, the three rate limiters, the authentication settings
// and the cap on how long one request may act as its principal.
type host struct {
	log       *slog.Logger
	app       *store.App[store.Principal]
	system    store.System[store.Principal]
	deps      store.Dependencies
	clients   clientResolver
	anonymous *requestLimiter
	oauth     *requestLimiter
	register  *requestLimiter
	healthy   func() bool

	bankLogoTransport http.RoundTripper
	assertions        RequestVerifier
	gateBinding       *golemisis.Binding[store.Principal]
	signIn            BrowserSignIn
	proxy             config.Proxy
	oidc              config.OIDC
	principalCap      time.Duration

	networkAddress      NetworkAddress
	untrustedForwarding sync.Once
}

// New builds the root handler. It mounts GraphQL (POST and GET, behind
// authentication that, in built-in mode, accepts JWT and API-key credentials; proxy
// mode uses the proxy assertion and OIDC mode JWT only), the session routes in
// built-in mode, the OIDC routes in OIDC mode, the bank callback, GET /healthz,
// the MCP endpoint with protected-resource metadata when available, logo and document
// routes, the configured OAuth routes (built-in mode only) and, when a UI handler
// is given, the UI at the root.
func New(cfg Config) http.Handler {
	clients := clientResolver{trusted: cfg.TrustedProxies}
	h := &host{
		log:       cfg.Logger,
		app:       cfg.App,
		system:    cfg.System,
		deps:      cfg.Deps,
		clients:   clients,
		anonymous: newAnonymousLimiter(clients),
		oauth:     newOAuthLimiter(clients),
		register:  newRegistrationLimiter(clients),
		healthy:   cfg.Healthy,

		bankLogoTransport: cfg.BankLogoTransport,
		assertions:        cfg.Assertions,
		gateBinding:       cfg.GateBinding,
		signIn:            cfg.BrowserSignIn,
		proxy:             cfg.Proxy,
		oidc:              cfg.OIDC,
		principalCap:      principalCapFor(cfg),

		networkAddress: cfg.NetworkAddress,
	}
	mux := http.NewServeMux()
	graphQL := h.authenticated(store.CredentialJWT, store.CredentialAPIKey)(withViewerZoneHeader(cfg.GraphQL))
	mux.Handle("POST "+graphQLPath, graphQL)
	mux.Handle("GET "+graphQLPath, graphQL)
	if h.deps.Auth.Builtin() {
		h.mountSession(mux)
	}
	if h.deps.Auth.Mode == config.AuthOIDC {
		h.mountOIDC(mux)
	}
	h.mountBankCallback(mux)
	mux.HandleFunc("GET "+healthPath, h.health)
	h.mountMCP(mux, cfg)
	if cfg.MCPApproval != nil {
		browser := h.authenticated(store.CredentialJWT)(cfg.MCPApproval)
		mux.Handle("GET "+MCPApprovalPath+"{id}", h.mcpApprovalPage(browser))
		mux.Handle("POST "+MCPApprovalPath+"{id}", h.requireOwnOrigin(browser))
	}
	for _, route := range h.logoRoutes() {
		mux.Handle(route.Pattern, h.routeHandler(route))
	}
	for _, route := range h.documentRoutes() {
		mux.Handle(route.Pattern, h.routeHandler(route))
	}
	if h.deps.Auth.Builtin() {
		for _, route := range cfg.OAuth {
			mux.Handle(route.Pattern, h.routeHandler(route))
		}
	}
	if cfg.UI != nil {
		mux.Handle("/", uiMount(cfg.UI))
	}
	return mux
}

// MCPApprovalPath prefixes the browser-only tool approval pages.
const MCPApprovalPath = "/v1/mcp-approval/"

// mountMCP mounts the MCP endpoint and its protected-resource metadata. Built-in
// mode requires a bearer token checked by the configured verifier; proxy mode
// checks the proxy assertion, supplying a placeholder bearer value so the
// bearer middleware runs; OIDC mode verifies the identity provider's access token
// and maps it to an existing user (see oidcMCPAuthenticated). Authentication
// challenges include a metadata URL when Nabu serves the metadata.
func (h *host) mountMCP(mux *http.ServeMux, cfg Config) {
	metadataURL := h.mountProtectedResourceMetadata(mux)
	verifier, guard := cfg.MCPVerifier, func(next http.Handler) http.Handler { return next }
	switch h.deps.Auth.Mode {
	case config.AuthProxy:
		verifier, guard = h.assertedMCPVerifier(), withBearerShape
	case config.AuthOIDC:
		mux.Handle(config.MCPPath, h.oidcMCPAuthenticated(metadataURL)(cfg.MCP))
		return
	}
	require := auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: metadataURL,
	})
	mux.Handle(config.MCPPath, guard(require(cfg.MCP)))
}

// mountProtectedResourceMetadata serves the OAuth protected-resource metadata of
// the MCP endpoint, naming its authorisation server and supported scopes, and
// returns the metadata URL advertised to clients. In proxy mode without a
// configured authorisation server nothing is mounted and the result is empty.
func (h *host) mountProtectedResourceMetadata(mux *http.ServeMux) string {
	endpoints := h.deps.Endpoints
	metadata := &oauthex.ProtectedResourceMetadata{
		Resource:               endpoints.MCPResource,
		AuthorizationServers:   []string{endpoints.Issuer},
		ScopesSupported:        []string{string(store.ScopeRead), string(store.ScopeReadWrite)},
		BearerMethodsSupported: []string{"header"},
	}
	if h.deps.Auth.Mode == config.AuthProxy {
		if h.proxy.AuthorizationServer == "" {
			return ""
		}
		metadata.AuthorizationServers = []string{h.proxy.AuthorizationServer}
		metadata.ScopesSupported = []string{h.deps.Auth.ReadScope, h.deps.Auth.WriteScope}
	}
	if h.deps.Auth.Mode == config.AuthOIDC {
		metadata.AuthorizationServers = []string{h.oidc.Issuer}
		metadata.ScopesSupported = []string{h.deps.Auth.ReadScope, h.deps.Auth.WriteScope}
	}
	handler := auth.ProtectedResourceMetadataHandler(metadata)
	mux.Handle(config.ProtectedResourceMetadataPath, handler)
	mux.Handle(config.ProtectedResourceMetadataPath+config.MCPPath, handler)
	return endpoints.MCPMetadata
}

// principalCapFor bounds the lifetime of a principal for this request. It uses
// the proxy socket lifetime in proxy mode and maxPrincipalWindow otherwise.
func principalCapFor(cfg Config) time.Duration {
	if cfg.Deps.Auth.Mode == config.AuthProxy {
		return cfg.Proxy.SocketLifetime
	}
	return maxPrincipalWindow
}

// routeHandler wraps a Route's handler. A request first passes the route's rate
// limiter; for a Session route it then must come from the application's own
// origin, and is authenticated with a JWT credential (a request with no credential
// continues as anonymous, and a rejected one gets 401); finally the handler runs.
func (h *host) routeHandler(route Route) http.Handler {
	handler := route.Handler
	if route.Session {
		handler = h.requireOwnOrigin(h.authenticated(store.CredentialJWT)(handler))
	}
	switch route.Bucket {
	case BucketOAuth:
		return h.oauth.throttle(handler)
	case BucketLogin:
		return h.anonymous.throttle(handler)
	case BucketRegistration:
		return h.register.throttle(handler)
	}
	return handler
}

// PrincipalFrom returns the principal that authentication attached to the
// request context; ok is false when none was attached.
func PrincipalFrom(ctx context.Context) (store.Principal, bool) {
	return principalFromContext(ctx)
}

// health serves GET /healthz: 200 "ok" while the worker is running, otherwise 503.
func (h *host) health(w http.ResponseWriter, _ *http.Request) {
	if !h.healthy() {
		http.Error(w, "worker not running", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

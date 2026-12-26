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

type Bucket int

const (
	BucketNone Bucket = iota
	BucketOAuth
	BucketLogin
	BucketRegistration
)

type Route struct {
	Pattern string
	Handler http.Handler
	Bucket  Bucket
	Session bool
}

type Config struct {
	Logger        *slog.Logger
	App           *store.App[store.Principal]
	System        store.System[store.Principal]
	Deps          store.Dependencies
	GraphQL       http.Handler
	MCP           http.Handler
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

type NetworkAddress interface {
	Address() netip.Addr
}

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

func principalCapFor(cfg Config) time.Duration {
	if cfg.Deps.Auth.Mode == config.AuthProxy {
		return cfg.Proxy.SocketLifetime
	}
	return maxPrincipalWindow
}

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

func PrincipalFrom(ctx context.Context) (store.Principal, bool) {
	return principalFromContext(ctx)
}

func (h *host) health(w http.ResponseWriter, _ *http.Request) {
	if !h.healthy() {
		http.Error(w, "worker not running", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

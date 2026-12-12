package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"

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
)

type Route struct {
	Pattern string
	Handler http.Handler
	Bucket  Bucket
	Session bool
}

type Config struct {
	Logger      *slog.Logger
	App         *store.App[store.Principal]
	System      store.System[store.Principal]
	Deps        store.Dependencies
	GraphQL     http.Handler
	MCP         http.Handler
	MCPVerifier auth.TokenVerifier
	OAuth       []Route
	UI          http.Handler
	Healthy     func() bool

	TrustedProxies []netip.Prefix
	NetworkAddress NetworkAddress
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
	healthy   func() bool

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
		healthy:   cfg.Healthy,

		networkAddress: cfg.NetworkAddress,
	}
	mux := http.NewServeMux()
	graphQL := h.authenticated(store.CredentialJWT, store.CredentialAPIKey)(withViewerZoneHeader(cfg.GraphQL))
	mux.Handle("POST "+graphQLPath, graphQL)
	mux.Handle("GET "+graphQLPath, graphQL)
	h.mountSession(mux)
	h.mountBankCallback(mux)
	mux.HandleFunc("GET "+healthPath, h.health)
	h.mountMCP(mux, cfg)
	for _, route := range h.logoRoutes() {
		mux.Handle(route.Pattern, h.routeHandler(route))
	}
	for _, route := range h.documentRoutes() {
		mux.Handle(route.Pattern, h.routeHandler(route))
	}
	for _, route := range cfg.OAuth {
		mux.Handle(route.Pattern, h.routeHandler(route))
	}
	if cfg.UI != nil {
		mux.Handle("/", uiMount(cfg.UI))
	}
	return mux
}

func (h *host) mountMCP(mux *http.ServeMux, cfg Config) {
	endpoints := h.deps.Endpoints
	metadata := &oauthex.ProtectedResourceMetadata{
		Resource:               endpoints.MCPResource,
		AuthorizationServers:   []string{endpoints.Issuer},
		ScopesSupported:        []string{string(store.ScopeRead), string(store.ScopeReadWrite)},
		BearerMethodsSupported: []string{"header"},
	}
	metadataHandler := auth.ProtectedResourceMetadataHandler(metadata)
	mux.Handle(config.ProtectedResourceMetadataPath, metadataHandler)
	mux.Handle(config.ProtectedResourceMetadataPath+config.MCPPath, metadataHandler)

	require := auth.RequireBearerToken(cfg.MCPVerifier, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: endpoints.MCPMetadata,
	})
	mux.Handle(config.MCPPath, require(cfg.MCP))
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

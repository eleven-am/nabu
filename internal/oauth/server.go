// Package oauth is nabu's OAuth 2.1 authorization server for MCP clients. It lets
// an MCP client obtain a bearer token for a signed-in nabu user, and provides the
// verifier that checks those tokens on the MCP endpoint.
//
// Flow, in the order a client meets it:
//   - metadata: GET /.well-known/oauth-authorization-server describes the server
//     (authorization code with PKCE S256, public clients only, no client secrets).
//   - client identity: a client is either registered dynamically (POST
//     /oauth/register) or identified by an https client_id URL whose metadata
//     document nabu fetches and caches (see cimd.go).
//   - authorize: GET /oauth/authorize validates the client, its registered
//     redirect URI, the PKCE challenge, scope and resource, stores a pending
//     request and redirects the browser to the UI's consent page.
//   - consent: the UI reads the pending request (GET /oauth/consent/request) and
//     posts the user's decision (POST /oauth/consent, which must come from the
//     application's own origin). Approval needs a signed-in user, checked by the
//     handler, and redirects back to the client with a single-use code; denial
//     needs no sign-in, only the pending request's handle, and redirects with
//     access_denied.
//   - token: POST /oauth/token exchanges the code (with the PKCE verifier) or a
//     refresh token for tokens; POST /oauth/revoke revokes a token.
//
// Scopes are read and read_write. The package validates request shape and
// redirect URIs; issuing, binding to the user, PKCE and resource checks, expiry
// and revocation are decided by the store, whose errors this package maps to OAuth
// error responses.
package oauth

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	// The paths are the OAuth endpoints Routes mounts, and the metadata document's location.
	authorizePath      = "/oauth/authorize"
	consentPath        = "/oauth/consent"
	consentRequestPath = "/oauth/consent/request"
	tokenPath          = "/oauth/token"
	registerPath       = "/oauth/register"
	revokePath         = "/oauth/revoke"
	metadataPath       = "/.well-known/oauth-authorization-server"
)

// Config holds what the server needs: the store application, its dependencies
// (issuer URL and clock are required), a logger and, optionally, the transport used
// to fetch client metadata documents (default: public addresses only).
type Config struct {
	App             *store.App[store.Principal]
	Deps            store.Dependencies
	Logger          *slog.Logger
	MetadataFetcher http.RoundTripper
}

// Route is the route type the HTTP host mounts.
type Route = httpapi.Route

// Server serves the OAuth endpoints for one nabu instance.
type Server struct {
	app     *store.App[store.Principal]
	system  store.System[store.Principal]
	deps    store.Dependencies
	log     *slog.Logger
	clients *clientDirectory
}

// New builds a Server. It fails if the app, logger, issuer URL or clock is missing.
func New(config Config) (*Server, error) {
	if config.App == nil || config.Logger == nil || config.Deps.Endpoints.Issuer == "" || config.Deps.Now == nil {
		return nil, errors.New("oauth server needs an app, a logger, a public url and a clock")
	}
	system := config.App.System()
	return &Server{
		app:     config.App,
		system:  system,
		deps:    config.Deps,
		log:     config.Logger,
		clients: newClientDirectory(system, config.Deps, newMetadataFetcher(config.MetadataFetcher, config.Deps.Now)),
	}, nil
}

// Routes returns the OAuth routes for the host to mount, each with the rate
// limit bucket that guards it: metadata (GET and OPTIONS), registration,
// authorize, consent request, token and revoke on their own limits, and the consent
// decision on the login limit, which must come from the application's own origin
// and passes through browser-session authentication that lets unauthenticated
// requests continue anonymously (the handler decides what that allows).
func (s *Server) Routes() []Route {
	return []Route{
		{Pattern: "GET " + metadataPath, Handler: http.HandlerFunc(s.metadata)},
		{Pattern: "OPTIONS " + metadataPath, Handler: http.HandlerFunc(s.metadata)},
		{Pattern: "POST " + registerPath, Handler: http.HandlerFunc(s.register), Bucket: httpapi.BucketRegistration},
		{Pattern: "GET " + authorizePath, Handler: http.HandlerFunc(s.authorize), Bucket: httpapi.BucketOAuth},
		{Pattern: "GET " + consentRequestPath, Handler: http.HandlerFunc(s.showConsentRequest), Bucket: httpapi.BucketOAuth},
		{Pattern: "POST " + consentPath, Handler: http.HandlerFunc(s.decideConsent), Bucket: httpapi.BucketLogin, Session: true},
		{Pattern: "POST " + tokenPath, Handler: http.HandlerFunc(s.token), Bucket: httpapi.BucketOAuth},
		{Pattern: "POST " + revokePath, Handler: http.HandlerFunc(s.revoke), Bucket: httpapi.BucketOAuth},
	}
}

// endpoint returns the absolute URL of a path on the issuer.
func (s *Server) endpoint(path string) string {
	return s.deps.Endpoints.Issuer + path
}

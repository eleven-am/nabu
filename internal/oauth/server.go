package oauth

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	authorizePath      = "/oauth/authorize"
	consentPath        = "/oauth/consent"
	consentRequestPath = "/oauth/consent/request"
	tokenPath          = "/oauth/token"
	registerPath       = "/oauth/register"
	revokePath         = "/oauth/revoke"
	metadataPath       = "/.well-known/oauth-authorization-server"
)

type Config struct {
	App             *store.App[store.Principal]
	Deps            store.Dependencies
	Logger          *slog.Logger
	MetadataFetcher http.RoundTripper
}

type Route = httpapi.Route

type Server struct {
	app     *store.App[store.Principal]
	system  store.System[store.Principal]
	deps    store.Dependencies
	log     *slog.Logger
	clients *clientDirectory
}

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

func (s *Server) endpoint(path string) string {
	return s.deps.Endpoints.Issuer + path
}

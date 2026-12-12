package oauth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	pkceChallengeLen   = 43
	pkceVerifierMinLen = 43
	pkceVerifierMaxLen = 128
	alphanumerics      = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	client, err := s.clients.resolve(r.Context(), query.Get("client_id"))
	if errors.Is(err, errUnknownClient) {
		s.log.WarnContext(r.Context(), "authorize for unknown client", "error", err)
		s.redirectToErrorPage(w, r, reasonClientUnknown)
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "resolve oauth client", "error", err)
		s.redirectToErrorPage(w, r, reasonUnavailable)
		return
	}
	redirectURI := query.Get("redirect_uri")
	if !redirectURIRegistered(client.RedirectURIs, redirectURI) {
		s.redirectToErrorPage(w, r, reasonRedirectUnregistered)
		return
	}
	request, refusal, ok := parseAuthorizationRequest(query, client.ClientID)
	if !ok {
		s.redirectError(w, r, redirectURI, query.Get("state"), refusal)
		return
	}
	handle, err := store.CreateOAuthAuthorizationRequest(r.Context(), s.system, s.deps, request)
	switch {
	case errors.Is(err, store.ErrOAuthInvalidTarget):
		s.redirectError(w, r, redirectURI, request.State, errInvalidTarget)
	case errors.Is(err, store.ErrOAuthRequestLimit):
		s.redirectError(w, r, redirectURI, request.State, errTemporarilyUnavailable)
	case err != nil:
		s.log.ErrorContext(r.Context(), "create oauth authorization request", "error", err)
		s.redirectError(w, r, redirectURI, request.State, errServerError)
	default:
		http.Redirect(w, r, s.endpoint(config.ConsentPath)+"?"+url.Values{"request": {handle}}.Encode(), http.StatusFound)
	}
}

func parseAuthorizationRequest(query url.Values, clientID string) (store.OAuthAuthorizationRequest, errorCode, bool) {
	request := store.OAuthAuthorizationRequest{
		ClientID:      clientID,
		RedirectURI:   query.Get("redirect_uri"),
		State:         query.Get("state"),
		CodeChallenge: query.Get("code_challenge"),
		Resource:      query.Get("resource"),
	}
	scope, scopeOK := parseScope(query.Get("scope"))
	request.Scope = scope
	switch {
	case query.Get("response_type") != "code":
		return request, errUnsupportedResponseType, false
	case query.Get("code_challenge_method") != "S256", !validPKCEChallenge(request.CodeChallenge):
		return request, errInvalidRequest, false
	case request.Resource == "":
		return request, errInvalidTarget, false
	case !scopeOK:
		return request, errInvalidScope, false
	}
	return request, "", true
}

func validPKCEChallenge(challenge string) bool {
	return len(challenge) == pkceChallengeLen && isBase64URL(challenge)
}

func validPKCEVerifier(verifier string) bool {
	return len(verifier) >= pkceVerifierMinLen && len(verifier) <= pkceVerifierMaxLen && isUnreserved(verifier)
}

func isBase64URL(value string) bool {
	return strings.Trim(value, alphanumerics+"-_") == ""
}

func isUnreserved(value string) bool {
	return strings.Trim(value, alphanumerics+"-._~") == ""
}

func (s *Server) redirectError(w http.ResponseWriter, r *http.Request, redirectURI, state string, code errorCode) {
	s.redirectToClient(w, r, http.StatusFound, redirectURI, clientErrorParams(code, state))
}

func clientErrorParams(code errorCode, state string) url.Values {
	return url.Values{
		"error":             {string(code)},
		"error_description": {errorDescriptions[code]},
		"state":             {state},
	}
}

func (s *Server) redirectToClient(w http.ResponseWriter, r *http.Request, status int, redirectURI string, params url.Values) {
	target, err := s.clientRedirectURL(redirectURI, params)
	if err != nil {
		s.log.ErrorContext(r.Context(), "stored redirect uri does not parse", "error", err)
		s.redirectToErrorPage(w, r, reasonUnavailable)
		return
	}
	http.Redirect(w, r, target, status)
}

func (s *Server) clientRedirectURL(redirectURI string, params url.Values) (string, error) {
	target, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	query := target.Query()
	for name, values := range params {
		if len(values) > 0 && values[0] != "" {
			query.Set(name, values[0])
		}
	}
	query.Set("iss", s.deps.Endpoints.Issuer)
	target.RawQuery = query.Encode()
	return target.String(), nil
}

func (s *Server) redirectToErrorPage(w http.ResponseWriter, r *http.Request, reason pageReason) {
	http.Redirect(w, r, s.endpoint(config.ConsentErrorPath)+"?"+url.Values{"reason": {string(reason)}}.Encode(), http.StatusSeeOther)
}

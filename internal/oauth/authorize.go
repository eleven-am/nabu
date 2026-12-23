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
	// Lengths and alphabet for PKCE values: a challenge is the 43-character S256 digest, a verifier 43 to 128 characters.
	pkceChallengeLen   = 43
	pkceVerifierMinLen = 43
	pkceVerifierMaxLen = 128
	alphanumerics      = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

// authorize handles GET /oauth/authorize. In order it:
//   - resolves the client; an unknown client or an unregistered redirect URI is
//     never redirected to the client, only to the UI's error page;
//   - validates the request (code response type, PKCE S256 challenge, resource,
//     scope) and, on failure, redirects the error to the client's redirect URI;
//   - stores the pending request through the store and redirects the browser to the
//     UI's consent page with its handle.
//
// Store refusals (invalid resource, too many pending requests) are redirected to
// the client as invalid_target and temporarily_unavailable.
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

// parseAuthorizationRequest builds the pending request from the query and
// returns the OAuth error code for the first problem found.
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

// validPKCEChallenge reports whether challenge is a 43-character base64url value.
func validPKCEChallenge(challenge string) bool {
	return len(challenge) == pkceChallengeLen && isBase64URL(challenge)
}

// validPKCEVerifier reports whether verifier is 43 to 128 unreserved characters.
func validPKCEVerifier(verifier string) bool {
	return len(verifier) >= pkceVerifierMinLen && len(verifier) <= pkceVerifierMaxLen && isUnreserved(verifier)
}

// isBase64URL reports whether value only uses base64url characters.
func isBase64URL(value string) bool {
	return strings.Trim(value, alphanumerics+"-_") == ""
}

// isUnreserved reports whether value only uses RFC 3986 unreserved characters.
func isUnreserved(value string) bool {
	return strings.Trim(value, alphanumerics+"-._~") == ""
}

// redirectError redirects the browser to the client's redirect URI with an OAuth error and the client's state.
func (s *Server) redirectError(w http.ResponseWriter, r *http.Request, redirectURI, state string, code errorCode) {
	s.redirectToClient(w, r, http.StatusFound, redirectURI, clientErrorParams(code, state))
}

// clientErrorParams builds the error redirect parameters.
func clientErrorParams(code errorCode, state string) url.Values {
	return url.Values{
		"error":             {string(code)},
		"error_description": {errorDescriptions[code]},
		"state":             {state},
	}
}

// redirectToClient redirects to the client's redirect URI with params. If the
// stored URI cannot be parsed, it sends the browser to the UI error page instead.
func (s *Server) redirectToClient(w http.ResponseWriter, r *http.Request, status int, redirectURI string, params url.Values) {
	target, err := s.clientRedirectURL(redirectURI, params)
	if err != nil {
		s.log.ErrorContext(r.Context(), "stored redirect uri does not parse", "error", err)
		s.redirectToErrorPage(w, r, reasonUnavailable)
		return
	}
	http.Redirect(w, r, target, status)
}

// clientRedirectURL adds the non-empty params and the issuer (iss) to the redirect URI's query.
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

// redirectToErrorPage sends the browser to the UI error page with a reason, for
// failures that must not be reported to the client's redirect URI.
func (s *Server) redirectToErrorPage(w http.ResponseWriter, r *http.Request, reason pageReason) {
	http.Redirect(w, r, s.endpoint(config.ConsentErrorPath)+"?"+url.Values{"reason": {string(reason)}}.Encode(), http.StatusSeeOther)
}

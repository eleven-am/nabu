package oauth

import (
	"errors"
	"mime"
	"net/http"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	// formContentType is the only accepted request encoding; maxFormBytes limits the body.
	formContentType = "application/x-www-form-urlencoded"
	maxFormBytes    = 64 << 10
)

// tokenResponse is the JSON token response: a Bearer access token, its lifetime in seconds, a refresh token and the granted scope.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// readForm parses a form-encoded body of at most 64 KiB; it returns false for any other content type or a malformed body.
func readForm(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != formContentType {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	return r.ParseForm() == nil
}

// presentsClientCredentials reports whether the request tries to authenticate the client, which this server does not support.
func presentsClientCredentials(r *http.Request) bool {
	return r.Header.Get("Authorization") != "" || r.PostForm.Has("client_secret")
}

// token handles POST /oauth/token for public clients. A request carrying client
// credentials is 401 invalid_client; grant_type authorization_code and
// refresh_token are handled, others are 400 unsupported_grant_type.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r) {
		writeError(w, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if presentsClientCredentials(r) {
		writeError(w, http.StatusUnauthorized, errInvalidClient)
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r)
	case "refresh_token":
		s.refreshToken(w, r)
	default:
		writeError(w, http.StatusBadRequest, errUnsupportedGrantType)
	}
}

// exchangeCode redeems an authorisation code. It requires the code, client id,
// redirect URI and a well-formed PKCE verifier, and lets the store verify them and
// issue the tokens.
func (s *Server) exchangeCode(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	exchange := store.OAuthCodeExchange{
		Code:         form.Get("code"),
		ClientID:     form.Get("client_id"),
		RedirectURI:  form.Get("redirect_uri"),
		CodeVerifier: form.Get("code_verifier"),
		Resource:     form.Get("resource"),
	}
	if exchange.Code == "" || exchange.ClientID == "" || exchange.RedirectURI == "" || !validPKCEVerifier(exchange.CodeVerifier) {
		writeError(w, http.StatusBadRequest, errInvalidRequest)
		return
	}
	tokens, err := store.ExchangeOAuthCode(r.Context(), s.system, s.deps, exchange)
	s.respondTokens(w, r, tokens, err)
}

// refreshToken exchanges a refresh token for new tokens. It requires the token and
// client id, accepts an optional narrower scope and optional resource, and lets
// the store validate them and issue the tokens.
func (s *Server) refreshToken(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	refresh := store.OAuthRefresh{
		RefreshToken: form.Get("refresh_token"),
		ClientID:     form.Get("client_id"),
		Resource:     form.Get("resource"),
	}
	if refresh.RefreshToken == "" || refresh.ClientID == "" {
		writeError(w, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if raw := form.Get("scope"); raw != "" {
		scope, ok := parseScope(raw)
		if !ok {
			writeError(w, http.StatusBadRequest, errInvalidScope)
			return
		}
		refresh.Scope = scope
	}
	tokens, err := store.RefreshOAuthToken(r.Context(), s.system, s.deps, refresh)
	s.respondTokens(w, r, tokens, err)
}

// respondTokens answers with the issued tokens, or maps the store's refusal to
// an OAuth error: invalid grant, invalid target or invalid scope give 400, any
// other failure is logged and answered 500.
func (s *Server) respondTokens(w http.ResponseWriter, r *http.Request, tokens store.OAuthTokenSet, err error) {
	switch {
	case errors.Is(err, store.ErrOAuthInvalidGrant):
		writeError(w, http.StatusBadRequest, errInvalidGrant)
	case errors.Is(err, store.ErrOAuthInvalidTarget):
		writeError(w, http.StatusBadRequest, errInvalidTarget)
	case errors.Is(err, store.ErrOAuthScopeExceeded):
		writeError(w, http.StatusBadRequest, errInvalidScope)
	case err != nil:
		s.log.ErrorContext(r.Context(), "issue oauth tokens", "error", err)
		writeError(w, http.StatusInternalServerError, errServerError)
	default:
		writeJSON(w, http.StatusOK, tokenResponse{
			AccessToken:  tokens.AccessToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(tokens.ExpiresIn.Seconds()),
			RefreshToken: tokens.RefreshToken,
			Scope:        string(tokens.Scope),
		})
	}
}

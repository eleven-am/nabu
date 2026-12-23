package oauth

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

// maxDecisionBytes limits the size of a consent decision body.
const maxDecisionBytes = 4096

// pageReason is the reason shown on the UI's authorisation error page.
type pageReason string

const (
	reasonClientUnknown        pageReason = "client_unknown"
	reasonRedirectUnregistered pageReason = "redirect_unregistered"
	reasonUnavailable          pageReason = "unavailable"
)

// consentReason is the failure reason returned to the consent page.
type consentReason string

const (
	reasonRequestExpired  consentReason = "request_expired"
	reasonScopeRejected   consentReason = "scope_rejected"
	reasonSignInRequired  consentReason = "signin_required"
	reasonInvalidDecision consentReason = "invalid_decision"
	reasonServerFailure   consentReason = "unavailable"
)

const (
	// The client kinds shown to the user: a client identified by a metadata document, or a dynamically registered one.
	clientKindMetadataDocument = "metadata_document"
	clientKindDynamic          = "dynamic"
)

// consentClient is what the consent page shows about a client; Host is set for metadata-document clients.
type consentClient struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Host string `json:"host,omitempty"`
}

// consentRequestView is a pending authorisation as shown to the user.
type consentRequestView struct {
	Client         consentClient `json:"client"`
	RedirectHost   string        `json:"redirectHost"`
	RequestedScope store.Scope   `json:"requestedScope"`
	ExpiresAt      time.Time     `json:"expiresAt"`
}

// consentDecision is the JSON body of the user's decision: the request handle, "approve" or "deny", and the scope approved.
type consentDecision struct {
	Request  string `json:"request"`
	Decision string `json:"decision"`
	Scope    string `json:"scope"`
}

// consentFailure is the JSON error body of the consent endpoints.
type consentFailure struct {
	Reason consentReason `json:"reason"`
}

// consentRedirect is the JSON body telling the UI where to send the browser next.
type consentRedirect struct {
	Redirect string `json:"redirect"`
}

// showConsentRequest handles GET /oauth/consent/request?request=handle. It
// returns the client's name and kind, the redirect host, the requested scope and
// the expiry of the pending request, so the user can decide. It does not require
// sign-in. An unknown or expired request gives 400 request_expired; other failures 500.
func (s *Server) showConsentRequest(w http.ResponseWriter, r *http.Request) {
	handle := r.URL.Query().Get("request")
	request, err := store.FindOAuthAuthorizationRequest(r.Context(), s.system, s.deps, handle)
	if errors.Is(err, store.ErrOAuthRequestNotFound) {
		writeConsentFailure(w, http.StatusBadRequest, reasonRequestExpired)
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "find oauth authorization request", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
		return
	}
	client, err := s.clients.resolve(r.Context(), request.ClientID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "resolve oauth client for consent", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
		return
	}
	writeJSON(w, http.StatusOK, consentRequestView{
		Client:         consentClientOf(client),
		RedirectHost:   hostOf(request.RedirectURI),
		RequestedScope: request.Scope,
		ExpiresAt:      request.ExpiresAt,
	})
}

// consentClientOf describes a client for the consent page.
func consentClientOf(client store.OAuthClientInfo) consentClient {
	if client.Kind == store.OAuthClientCIMD {
		return consentClient{Name: client.Name, Kind: clientKindMetadataDocument, Host: hostOf(client.ClientID)}
	}
	return consentClient{Name: client.Name, Kind: clientKindDynamic}
}

// decideConsent handles POST /oauth/consent. The route requires the application's
// own origin and runs browser-session authentication, but an unauthenticated
// request still reaches this handler. The body must be JSON with an "approve" or
// "deny" decision; anything else is 400 invalid_decision. Approval requires an
// authenticated user (401 signin_required otherwise); denial requires no sign-in,
// so any own-origin request holding the pending request's handle can deny it.
func (s *Server) decideConsent(w http.ResponseWriter, r *http.Request) {
	decision, ok := readConsentDecision(w, r)
	if !ok {
		writeConsentFailure(w, http.StatusBadRequest, reasonInvalidDecision)
		return
	}
	switch decision.Decision {
	case "deny":
		s.deny(w, r, decision)
	case "approve":
		s.approve(w, r, decision)
	default:
		writeConsentFailure(w, http.StatusBadRequest, reasonInvalidDecision)
	}
}

// readConsentDecision reads the JSON decision (at most 4096 bytes, no unknown fields).
func readConsentDecision(w http.ResponseWriter, r *http.Request) (consentDecision, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return consentDecision{}, false
	}
	var decision consentDecision
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDecisionBytes))
	decoder.DisallowUnknownFields()
	return decision, decoder.Decode(&decision) == nil
}

// deny rejects the pending request through the store and answers with the
// client's redirect carrying access_denied.
func (s *Server) deny(w http.ResponseWriter, r *http.Request, decision consentDecision) {
	request, err := store.DenyOAuthAuthorization(r.Context(), s.system, s.deps, decision.Request)
	if errors.Is(err, store.ErrOAuthRequestNotFound) {
		writeConsentFailure(w, http.StatusBadRequest, reasonRequestExpired)
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "deny oauth authorization", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
		return
	}
	s.writeClientRedirect(w, r, request.RedirectURI, clientErrorParams(errAccessDenied, request.State))
}

// approve grants the pending request to the signed-in user for the chosen scope
// and answers with the client's redirect carrying the authorisation code and
// state. An empty or invalid scope is 400 scope_rejected, as is a scope wider than
// the request; an unknown request is 400 request_expired; an unauthenticated
// caller is 401 signin_required.
func (s *Server) approve(w http.ResponseWriter, r *http.Request, decision consentDecision) {
	principal, _ := httpapi.PrincipalFrom(r.Context())
	if !principal.Authenticated {
		writeConsentFailure(w, http.StatusUnauthorized, reasonSignInRequired)
		return
	}
	scope, ok := parseScope(decision.Scope)
	if !ok || decision.Scope == "" {
		writeConsentFailure(w, http.StatusBadRequest, reasonScopeRejected)
		return
	}
	approved, err := store.ApproveOAuthAuthorization(r.Context(), s.system, s.deps, store.OAuthApproval{Handle: decision.Request, UserID: principal.UserID, Scope: scope})
	switch {
	case errors.Is(err, store.ErrOAuthRequestNotFound):
		writeConsentFailure(w, http.StatusBadRequest, reasonRequestExpired)
	case errors.Is(err, store.ErrOAuthScopeExceeded):
		writeConsentFailure(w, http.StatusBadRequest, reasonScopeRejected)
	case err != nil:
		s.log.ErrorContext(r.Context(), "approve oauth authorization", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
	default:
		s.writeClientRedirect(w, r, approved.RedirectURI, url.Values{"code": {approved.Code}, "state": {approved.State}})
	}
}

// writeClientRedirect answers with the client's redirect URL as JSON for the UI to follow.
func (s *Server) writeClientRedirect(w http.ResponseWriter, r *http.Request, redirectURI string, params url.Values) {
	target, err := s.clientRedirectURL(redirectURI, params)
	if err != nil {
		s.log.ErrorContext(r.Context(), "stored redirect uri does not parse", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
		return
	}
	writeJSON(w, http.StatusOK, consentRedirect{Redirect: target})
}

// writeConsentFailure writes a consent failure with the given status and reason.
func writeConsentFailure(w http.ResponseWriter, status int, reason consentReason) {
	writeJSON(w, status, consentFailure{Reason: reason})
}

// hostOf returns the host of a URL, or the input unchanged when it has none.
func hostOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	return parsed.Host
}

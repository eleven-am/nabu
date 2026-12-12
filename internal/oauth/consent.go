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

const maxDecisionBytes = 4096

type pageReason string

const (
	reasonClientUnknown        pageReason = "client_unknown"
	reasonRedirectUnregistered pageReason = "redirect_unregistered"
	reasonUnavailable          pageReason = "unavailable"
)

type consentReason string

const (
	reasonRequestExpired  consentReason = "request_expired"
	reasonScopeRejected   consentReason = "scope_rejected"
	reasonSignInRequired  consentReason = "signin_required"
	reasonInvalidDecision consentReason = "invalid_decision"
	reasonServerFailure   consentReason = "unavailable"
)

const (
	clientKindMetadataDocument = "metadata_document"
	clientKindDynamic          = "dynamic"
)

type consentClient struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Host string `json:"host,omitempty"`
}

type consentRequestView struct {
	Client         consentClient `json:"client"`
	RedirectHost   string        `json:"redirectHost"`
	RequestedScope store.Scope   `json:"requestedScope"`
	ExpiresAt      time.Time     `json:"expiresAt"`
}

type consentDecision struct {
	Request  string `json:"request"`
	Decision string `json:"decision"`
	Scope    string `json:"scope"`
}

type consentFailure struct {
	Reason consentReason `json:"reason"`
}

type consentRedirect struct {
	Redirect string `json:"redirect"`
}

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

func consentClientOf(client store.OAuthClientInfo) consentClient {
	if client.Kind == store.OAuthClientCIMD {
		return consentClient{Name: client.Name, Kind: clientKindMetadataDocument, Host: hostOf(client.ClientID)}
	}
	return consentClient{Name: client.Name, Kind: clientKindDynamic}
}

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

func (s *Server) writeClientRedirect(w http.ResponseWriter, r *http.Request, redirectURI string, params url.Values) {
	target, err := s.clientRedirectURL(redirectURI, params)
	if err != nil {
		s.log.ErrorContext(r.Context(), "stored redirect uri does not parse", "error", err)
		writeConsentFailure(w, http.StatusInternalServerError, reasonServerFailure)
		return
	}
	writeJSON(w, http.StatusOK, consentRedirect{Redirect: target})
}

func writeConsentFailure(w http.ResponseWriter, status int, reason consentReason) {
	writeJSON(w, status, consentFailure{Reason: reason})
}

func hostOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	return parsed.Host
}

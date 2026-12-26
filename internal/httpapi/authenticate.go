package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	bearerScheme       = "Bearer"
	maxPrincipalWindow = 15 * time.Minute
)

type presentedCredential struct {
	raw           string
	allowed       []store.CredentialKind
	sessionCookie bool
}

func (p presentedCredential) anonymous() bool {
	return p.raw == ""
}

func (h *host) permittedKinds(requested []store.CredentialKind) []store.CredentialKind {
	if h.deps.Auth.Mode != config.AuthOIDC {
		return requested
	}
	return slices.DeleteFunc(slices.Clone(requested), func(kind store.CredentialKind) bool { return kind != store.CredentialJWT })
}

func (h *host) authenticated(requested ...store.CredentialKind) func(http.Handler) http.Handler {
	if h.deps.Auth.Mode == config.AuthProxy {
		if h.deps.Auth.Profile == config.ProfileIsis {
			return h.isisAuthenticated
		}
		return h.assertionAuthenticated
	}
	allowed := h.permittedKinds(requested)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			presented, ok := h.presentedCredential(w, r, allowed)
			if !ok {
				return
			}
			if presented.anonymous() {
				h.serveAnonymous(w, r, next)
				return
			}
			principal, credential, err := h.resolve(r.Context(), presented)
			switch {
			case errors.Is(err, store.ErrCredentialRejected):
				h.refuseCredential(w, r, next)
			case err != nil:
				h.log.ErrorContext(r.Context(), "bearer authentication failed", "error", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			default:
				h.serveAuthenticated(w, r, next, presented, principal, credential)
			}
		})
	}
}

func (h *host) serveAnonymous(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if h.anonymous.admit(w, r) {
		next.ServeHTTP(w, asAnonymous(r))
	}
}

func (h *host) serveAuthenticated(w http.ResponseWriter, r *http.Request, next http.Handler, presented presentedCredential, principal store.Principal, credential store.Credential) {
	ctx, cancel := context.WithTimeout(withPrincipal(r.Context(), principal), h.principalWindow(credential))
	defer cancel()
	if credential.Kind == store.CredentialJWT || credential.Kind == store.CredentialExternal {
		ctx = store.WithPresentUser(ctx, h.presentUser(r))
	}
	if presented.sessionCookie && !isLiveUpgrade(r) {
		h.renewSession(w, r, principal, credential)
	}
	next.ServeHTTP(w, r.WithContext(ctx))
}

func asAnonymous(r *http.Request) *http.Request {
	if isLiveUpgrade(r) {
		return r
	}
	return r.WithContext(withPrincipal(r.Context(), store.Principal{}))
}

func (h *host) refuseCredential(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if !isLiveUpgrade(r) {
		rejectCredential(w)
		return
	}
	if h.anonymous.admit(w, r) {
		next.ServeHTTP(w, r)
	}
}

func isLiveUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && websocket.IsWebSocketUpgrade(r)
}

func (h *host) presentUser(r *http.Request) enablebanking.PSUHeaders {
	if h.clients.forwardedByUntrustedPeer(r) {
		h.untrustedForwarding.Do(func() {
			h.log.WarnContext(r.Context(), "a request was forwarded by a proxy nabu does not trust, so its user is not taken as present; set NABU_TRUSTED_PROXIES to the proxy's address")
		})
		return enablebanking.PSUHeaders{}
	}
	address, _ := h.clients.address(r)
	var networkAddress netip.Addr
	if h.networkAddress != nil {
		networkAddress = h.networkAddress.Address()
	}
	return enablebanking.CapturePSUHeaders(enablebanking.PSUAddressOf(address, networkAddress), r.Header)
}

func (h *host) presentedCredential(w http.ResponseWriter, r *http.Request, allowed []store.CredentialKind) (presentedCredential, bool) {
	if header := r.Header.Get("Authorization"); header != "" {
		raw, ok := bearerValue(header)
		if !ok {
			rejectCredential(w)
			return presentedCredential{}, false
		}
		return presentedCredential{raw: raw, allowed: allowed}, true
	}
	cookie, err := r.Cookie(h.deps.Endpoints.SessionCookie.Name)
	if err != nil {
		return presentedCredential{}, true
	}
	if !h.fromOwnOrigin(r) {
		rejectOrigin(w)
		return presentedCredential{}, false
	}
	return presentedCredential{raw: cookie.Value, allowed: []store.CredentialKind{store.CredentialJWT}, sessionCookie: true}, true
}

func bearerValue(header string) (string, bool) {
	scheme, raw, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, bearerScheme) || raw == "" {
		return "", false
	}
	return raw, true
}

func (h *host) resolve(ctx context.Context, presented presentedCredential) (store.Principal, store.Credential, error) {
	principal, credential, err := store.AuthenticateBearer(ctx, h.system, h.deps, presented.raw)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	if !slices.Contains(presented.allowed, credential.Kind) {
		return store.Principal{}, store.Credential{}, store.ErrCredentialRejected
	}
	return principal, credential, nil
}

func (h *host) principalWindow(credential store.Credential) time.Duration {
	return min(h.principalCap, credential.ExpiresAt.Sub(h.deps.Now()))
}

func (h *host) fromOwnOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && origin == h.deps.Endpoints.Origin
}

func (h *host) requireOwnOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.fromOwnOrigin(r) {
			next.ServeHTTP(w, r)
			return
		}
		rejectOrigin(w)
	})
}

func rejectCredential(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthenticated", http.StatusUnauthorized)
}

func rejectOrigin(w http.ResponseWriter) {
	http.Error(w, "forbidden origin", http.StatusForbidden)
}

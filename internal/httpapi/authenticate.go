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
	// bearerScheme is the Authorization scheme accepted; maxPrincipalWindow bounds
	// how long one request may act as its principal outside proxy mode.
	bearerScheme       = "Bearer"
	maxPrincipalWindow = 15 * time.Minute
)

// presentedCredential is a credential taken from a request: its raw value, the
// credential kinds it may be, and whether it came from the session cookie.
type presentedCredential struct {
	raw           string
	allowed       []store.CredentialKind
	sessionCookie bool
}

// anonymous reports whether the request presented no credential.
func (p presentedCredential) anonymous() bool {
	return p.raw == ""
}

// permittedKinds narrows the credential kinds a route accepts: in OIDC mode only
// JWT credentials are allowed, otherwise the requested kinds.
func (h *host) permittedKinds(requested []store.CredentialKind) []store.CredentialKind {
	if h.deps.Auth.Mode != config.AuthOIDC {
		return requested
	}
	return slices.DeleteFunc(slices.Clone(requested), func(kind store.CredentialKind) bool { return kind != store.CredentialJWT })
}

// authenticated returns middleware that identifies the caller and attaches a
// principal to the request context. Proxy mode delegates to the Golem binding
// for the isis profile or to assertionAuthenticated for the standard profile.
// Other modes resolve the bearer token or session cookie to a principal and
// accept the credential kinds permitted for the route.
// - no credential: continues as an anonymous principal, after the anonymous rate limit;
// - a rejected credential: 401, except on a WebSocket upgrade, which continues anonymously;
// - a lookup failure: logged, 500.
// The principal is valid for a bounded window, after which the request context is cancelled.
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

// serveAnonymous applies the anonymous rate limit before continuing.
func (h *host) serveAnonymous(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if h.anonymous.admit(w, r) {
		next.ServeHTTP(w, asAnonymous(r))
	}
}

// serveAuthenticated runs next with the principal in the request context, bounded
// by the credential's remaining life. For JWT and external credentials it also
// records the user's present-user headers, and a session cookie is renewed
// (except on WebSocket upgrades).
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

// asAnonymous marks the request as anonymous by attaching an empty principal;
// a WebSocket upgrade is passed on unchanged.
func asAnonymous(r *http.Request) *http.Request {
	if isLiveUpgrade(r) {
		return r
	}
	return r.WithContext(withPrincipal(r.Context(), store.Principal{}))
}

// refuseCredential answers a rejected credential: 401 with a Bearer challenge,
// except on a WebSocket upgrade, which is let through after the anonymous rate limit.
func (h *host) refuseCredential(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if !isLiveUpgrade(r) {
		rejectCredential(w)
		return
	}
	if h.anonymous.admit(w, r) {
		next.ServeHTTP(w, r)
	}
}

// isLiveUpgrade reports whether the request is a WebSocket upgrade (a GET), as
// used by GraphQL subscriptions.
func isLiveUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && websocket.IsWebSocketUpgrade(r)
}

// presentUser captures the end user's address and browser headers, passed on to
// the bank API as proof that the user is present. When the request was forwarded
// by a proxy that is not trusted, the user is not taken as present and a warning
// is logged once.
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

// presentedCredential extracts the credential: an Authorization header must be a
// well-formed bearer value (otherwise 401); with no header, the session cookie
// is used, but only if the request carries the application's own Origin (otherwise
// 403), and only as a JWT. No header and no cookie means anonymous.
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

// bearerValue returns the token of a "Bearer <token>" header value; the scheme is case-insensitive and the token must be non-empty.
func bearerValue(header string) (string, bool) {
	scheme, raw, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, bearerScheme) || raw == "" {
		return "", false
	}
	return raw, true
}

// resolve verifies the raw credential with the store and returns its principal,
// rejecting a credential whose kind the route does not accept.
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

// principalWindow returns how long the request may act as the principal: the
// credential's remaining life, capped at the host's limit.
func (h *host) principalWindow(credential store.Credential) time.Duration {
	return min(h.principalCap, credential.ExpiresAt.Sub(h.deps.Now()))
}

// fromOwnOrigin reports whether the request has an Origin header equal to the application's own origin.
func (h *host) fromOwnOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && origin == h.deps.Endpoints.Origin
}

// requireOwnOrigin is middleware that answers 403 unless the request is from the application's own origin.
func (h *host) requireOwnOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.fromOwnOrigin(r) {
			next.ServeHTTP(w, r)
			return
		}
		rejectOrigin(w)
	})
}

// rejectCredential writes a 401 "unauthenticated" with a Bearer challenge.
func rejectCredential(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthenticated", http.StatusUnauthorized)
}

// rejectOrigin writes a 403 "forbidden origin".
func rejectOrigin(w http.ResponseWriter) {
	http.Error(w, "forbidden origin", http.StatusForbidden)
}

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/store"
)

const mcpBearerPlaceholder = "asserted-by-proxy"

var (
	// The err values classify why a proxy assertion could not be used: absent,
	// presented from another origin, not from a trusted proxy, or unverifiable.
	errNoAssertion           = errors.New("no proxy assertion presented")
	errForeignOrigin         = errors.New("proxy assertion presented from a foreign origin")
	errAssertionPeer         = fmt.Errorf("%w: the assertion did not arrive from a trusted proxy", store.ErrCredentialRejected)
	errAssertionsUnavailable = errors.New("proxy assertion verification is unavailable")
)

// RequestVerifier checks the identity assertion a trusted reverse proxy attaches
// to a request and returns the external identity it carries. Implementations
// report identity.ErrUnavailable when they cannot verify at the moment.
type RequestVerifier interface {
	Verify(r *http.Request) (store.ExternalIdentity, error)
}

// assertionAuthenticated is the proxy-mode authentication middleware. It
// resolves the proxy's assertion to a principal for the API surface:
// - no assertion: continues as anonymous after the anonymous rate limit;
// - an Origin other than the application's: 403;
// - a rejected assertion: 401, except on a WebSocket upgrade;
// - an identity without access: 403, except on a WebSocket upgrade;
// - any other failure: logged, 500.
func (h *host) assertionAuthenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceAPI)
		switch {
		case errors.Is(err, errNoAssertion):
			if h.anonymous.admit(w, r) {
				next.ServeHTTP(w, asAnonymous(r))
			}
		case errors.Is(err, errForeignOrigin):
			rejectOrigin(w)
		case errors.Is(err, store.ErrCredentialRejected):
			h.refuseCredential(w, r, next)
		case errors.Is(err, store.ErrExternalAccessDenied):
			h.refuseAccess(w, r, next)
		case err != nil:
			h.log.ErrorContext(r.Context(), "proxy authentication failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			h.serveAuthenticated(w, r, next, presentedCredential{}, principal, credential)
		}
	})
}

// refuseAccess answers an identity that is valid but not allowed in: 403, except
// on a WebSocket upgrade, which is treated like a rejected credential.
func (h *host) refuseAccess(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if isLiveUpgrade(r) {
		h.refuseCredential(w, r, next)
		return
	}
	http.Error(w, "forbidden", http.StatusForbidden)
}

// assertedPrincipal turns the proxy assertion into a principal for a surface.
// It requires the assertion header, an Origin (if sent) equal to the
// application's, and a peer that is a trusted proxy; the assertion is then
// verified by the RequestVerifier and signed in through the store. The credential
// expires with the assertion, or after the socket lifetime for a WebSocket upgrade.
func (h *host) assertedPrincipal(r *http.Request, surface store.ExternalSurface) (store.Principal, store.Credential, error) {
	if r.Header.Get(h.proxy.AssertionHeader) == "" {
		return store.Principal{}, store.Credential{}, errNoAssertion
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != h.deps.Endpoints.Origin {
		return store.Principal{}, store.Credential{}, errForeignOrigin
	}
	if !h.clients.fromTrustedPeer(r) {
		return store.Principal{}, store.Credential{}, errAssertionPeer
	}
	if h.assertions == nil {
		return store.Principal{}, store.Credential{}, errAssertionsUnavailable
	}
	verified, err := h.verifiedIdentity(r)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, verified, surface)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	return principal, store.Credential{Kind: store.CredentialExternal, ExpiresAt: h.assertionExpiry(r, verified)}, nil
}

// verifiedIdentity verifies the assertion with the RequestVerifier. An
// unavailable verifier maps to errAssertionsUnavailable; any other failure to a
// rejected credential.
func (h *host) verifiedIdentity(r *http.Request) (store.ExternalIdentity, error) {
	verified, err := h.assertions.Verify(r)
	switch {
	case errors.Is(err, identity.ErrUnavailable):
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", errAssertionsUnavailable, err)
	case err != nil:
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", store.ErrCredentialRejected, err)
	}
	return verified, nil
}

// assertionExpiry returns when the credential built from the assertion ends.
func (h *host) assertionExpiry(r *http.Request, verified store.ExternalIdentity) time.Time {
	if isLiveUpgrade(r) {
		return h.deps.Now().Add(h.proxy.SocketLifetime)
	}
	return verified.ValidUntil
}

// assertedMCPVerifier returns the MCP token verifier of proxy mode: it ignores
// the bearer value and authenticates the proxy assertion for the MCP surface.
func (h *host) assertedMCPVerifier() auth.TokenVerifier {
	return func(_ context.Context, _ string, r *http.Request) (*auth.TokenInfo, error) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceMCP)
		if err != nil {
			return nil, h.mcpRefusal(r, err)
		}
		return TokenInfoFor(principal, credential.ExpiresAt), nil
	}
}

// mcpRefusal translates a failure of the MCP assertion into the error returned
// to the bearer middleware: an unknown external identity is passed through, a
// missing, foreign, rejected or denied assertion is an invalid token, and anything
// else is logged and reported as unavailable.
func (h *host) mcpRefusal(r *http.Request, err error) error {
	switch {
	case errors.Is(err, store.ErrExternalIdentityUnknown):
		return err
	case errors.Is(err, errNoAssertion), errors.Is(err, errForeignOrigin),
		errors.Is(err, store.ErrCredentialRejected), errors.Is(err, store.ErrExternalAccessDenied):
		return auth.ErrInvalidToken
	default:
		h.log.ErrorContext(r.Context(), "verify mcp credential", "error", err)
		return errAssertionsUnavailable
	}
}

// withBearerShape ensures the request has a well-formed Authorization bearer
// header, adding the placeholder when it has none, so the bearer middleware
// reaches the verifier that reads the proxy assertion.
func withBearerShape(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerValue(r.Header.Get("Authorization")); !ok {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", bearerScheme+" "+mcpBearerPlaceholder)
		}
		next.ServeHTTP(w, r)
	})
}

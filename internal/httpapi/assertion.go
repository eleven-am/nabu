package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	sdk "github.com/eleven-am/isis-sdk/go"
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

// isisAuthenticated binds the browser request through Golem and passes the
// resolved Nabu principal and present-user headers to the protected handler.
func (h *host) isisAuthenticated(next http.Handler) http.Handler {
	if h.gateBinding == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "gateway authentication unavailable", http.StatusServiceUnavailable)
		})
	}
	return h.gateBinding.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, _ := h.gateBinding.PrincipalFromContext(r.Context())
		if !principal.Authenticated {
			h.serveAnonymous(w, r, next)
			return
		}
		ctx := store.WithPresentUser(withPrincipal(r.Context(), principal), h.presentUser(r))
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
}

// assertionAuthenticated resolves the standard proxy assertion to a principal.
// A trusted caller without an assertion is handled as anonymous. Rejected
// credentials and denied access use the HTTP or WebSocket refusal path.
func (h *host) assertionAuthenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceAPI)
		switch {
		case errors.Is(err, errNoAssertion):
			h.serveAnonymous(w, r, next)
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

// assertedPrincipal verifies the gateway assertion and signs the identity into
// the requested Nabu surface. The credential expires with the assertion or,
// for a WebSocket on this path, after the configured socket lifetime.
func (h *host) assertedPrincipal(r *http.Request, surface store.ExternalSurface) (store.Principal, store.Credential, error) {
	if h.assertions == nil {
		return store.Principal{}, store.Credential{}, errAssertionsUnavailable
	}
	verified, err := h.verifiedIdentity(r)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	expiresAt := verified.ValidUntil
	if isLiveUpgrade(r) {
		expiresAt = h.deps.Now().Add(h.proxy.SocketLifetime)
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, verified, surface)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	return principal, store.Credential{Kind: store.CredentialExternal, ExpiresAt: expiresAt}, nil
}

// verifiedIdentity uses the gateway verifier and maps missing assertions,
// untrusted peers, foreign origins, and verifier outages to their HTTP-layer errors.
func (h *host) verifiedIdentity(r *http.Request) (store.ExternalIdentity, error) {
	verified, err := h.assertions.Verify(r)
	switch {
	case errors.Is(err, identity.ErrUnavailable):
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", errAssertionsUnavailable, err)
	case errors.Is(err, golemisis.ErrNoCredential), errors.Is(err, sdk.ErrNoCredential):
		return store.ExternalIdentity{}, errNoAssertion
	case errors.Is(err, sdk.ErrUntrustedSource):
		return store.ExternalIdentity{}, errAssertionPeer
	case errors.Is(err, sdk.ErrCrossOrigin):
		return store.ExternalIdentity{}, errForeignOrigin
	case err != nil:
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", store.ErrCredentialRejected, err)
	}
	return verified, nil
}

// assertedMCPVerifier verifies the proxy assertion for the MCP surface.
// For write receipts it relies on the trusted gateway to forward the bearer
// credential that produced the assertion.
func (h *host) assertedMCPVerifier() auth.TokenVerifier {
	return func(_ context.Context, bearer string, r *http.Request) (*auth.TokenInfo, error) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceMCP)
		if err != nil {
			return nil, h.mcpRefusal(r, err)
		}
		if bearer != mcpBearerPlaceholder {
			principal = principal.WithMCPBearer(bearer)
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

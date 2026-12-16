package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/store"
)

const mcpBearerPlaceholder = "asserted-by-proxy"

var (
	errNoAssertion           = errors.New("no proxy assertion presented")
	errForeignOrigin         = errors.New("proxy assertion presented from a foreign origin")
	errAssertionPeer         = fmt.Errorf("%w: the assertion did not arrive from a trusted proxy", store.ErrCredentialRejected)
	errAssertionsUnavailable = errors.New("proxy assertion verification is unavailable")
)

type AssertionVerifier interface {
	Verify(ctx context.Context, raw string) (store.ExternalIdentity, error)
}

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

func (h *host) refuseAccess(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if isLiveUpgrade(r) {
		h.refuseCredential(w, r, next)
		return
	}
	http.Error(w, "forbidden", http.StatusForbidden)
}

func (h *host) assertedPrincipal(r *http.Request, surface store.ExternalSurface) (store.Principal, store.Credential, error) {
	raw := r.Header.Get(h.proxy.AssertionHeader)
	if raw == "" {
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
	identity, err := h.assertions.Verify(r.Context(), raw)
	if err != nil {
		return store.Principal{}, store.Credential{}, fmt.Errorf("%w: %w", store.ErrCredentialRejected, err)
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, identity, surface)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	return principal, store.Credential{Kind: store.CredentialExternal, ExpiresAt: h.assertionExpiry(identity)}, nil
}

func (h *host) assertionExpiry(identity store.ExternalIdentity) time.Time {
	return minTime(identity.ValidUntil, h.deps.Now().Add(h.proxy.SocketLifetime))
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (h *host) assertedMCPVerifier() auth.TokenVerifier {
	return func(ctx context.Context, _ string, r *http.Request) (*auth.TokenInfo, error) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceMCP)
		switch {
		case err == nil:
			return TokenInfoFor(principal, credential.ExpiresAt), nil
		case errors.Is(err, errNoAssertion), errors.Is(err, errForeignOrigin),
			errors.Is(err, store.ErrCredentialRejected), errors.Is(err, store.ErrExternalAccessDenied):
			return nil, auth.ErrInvalidToken
		default:
			h.log.ErrorContext(ctx, "verify mcp proxy assertion", "error", err)
			return nil, errAssertionsUnavailable
		}
	}
}

func withBearerShape(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerValue(r.Header.Get("Authorization")); !ok {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", bearerScheme+" "+mcpBearerPlaceholder)
		}
		next.ServeHTTP(w, r)
	})
}

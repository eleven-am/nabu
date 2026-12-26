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
	errNoAssertion           = errors.New("no proxy assertion presented")
	errForeignOrigin         = errors.New("proxy assertion presented from a foreign origin")
	errAssertionPeer         = fmt.Errorf("%w: the assertion did not arrive from a trusted proxy", store.ErrCredentialRejected)
	errAssertionsUnavailable = errors.New("proxy assertion verification is unavailable")
)

type RequestVerifier interface {
	Verify(r *http.Request) (store.ExternalIdentity, error)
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
	expiresAt := verified.ValidUntil
	if isLiveUpgrade(r) {
		now := h.deps.Now()
		expiresAt = h.liveAssertionExpiry(now, verified.CredentialValidUntil)
		if !expiresAt.After(now) {
			return store.Principal{}, store.Credential{}, store.ErrCredentialRejected
		}
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, verified, surface)
	if err != nil {
		return store.Principal{}, store.Credential{}, err
	}
	return principal, store.Credential{Kind: store.CredentialExternal, ExpiresAt: expiresAt}, nil
}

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

func (h *host) liveAssertionExpiry(now, credentialExpiry time.Time) time.Time {
	socketLimit := now.Add(h.proxy.SocketLifetime)
	if !credentialExpiry.IsZero() && credentialExpiry.Before(socketLimit) {
		return credentialExpiry
	}
	return socketLimit
}

func (h *host) assertedMCPVerifier() auth.TokenVerifier {
	return func(_ context.Context, _ string, r *http.Request) (*auth.TokenInfo, error) {
		principal, credential, err := h.assertedPrincipal(r, store.SurfaceMCP)
		if err != nil {
			return nil, h.mcpRefusal(r, err)
		}
		return TokenInfoFor(principal, credential.ExpiresAt), nil
	}
}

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

func withBearerShape(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerValue(r.Header.Get("Authorization")); !ok {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", bearerScheme+" "+mcpBearerPlaceholder)
		}
		next.ServeHTTP(w, r)
	})
}

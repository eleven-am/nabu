package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	appRoot             = "/"
	oidcErrorParameter  = "sso_error"
	oidcInvalidState    = "invalid_state"
	oidcProviderDenied  = "provider_denied"
	oidcAccessRefused   = "access_refused"
	oidcSignInFailed    = "sign_in_failed"
	oidcUnknownIdentity = "sign in to nabu in the browser first"
)

type BrowserSignIn interface {
	SignIn(w http.ResponseWriter, r *http.Request) error
	Complete(w http.ResponseWriter, r *http.Request) (store.ExternalIdentity, error)
	SignOutURL(returnTo string) string
}

func (h *host) mountOIDC(mux *http.ServeMux) {
	mux.Handle("GET "+config.OIDCStartPath, h.anonymous.throttle(http.HandlerFunc(h.startOIDC)))
	mux.Handle("GET "+config.OIDCCallbackPath, h.anonymous.throttle(http.HandlerFunc(h.finishOIDC)))
	mux.Handle("POST "+config.OIDCSignOutPath, h.requireOwnOrigin(http.HandlerFunc(h.signOutOIDC)))
}

func (h *host) startOIDC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.signIn.SignIn(w, r); err != nil {
		h.log.ErrorContext(r.Context(), "starting the oidc sign-in failed", "error", err)
		redirectWithOIDCError(w, r, oidcSignInFailed)
	}
}

func (h *host) finishOIDC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	verified, err := h.signIn.Complete(w, r)
	if err != nil {
		h.log.WarnContext(r.Context(), "oidc sign-in was not completed", "error", err)
		redirectWithOIDCError(w, r, oidcCodeFor(err))
		return
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, verified, store.SurfaceAPI)
	if err != nil {
		h.refuseOIDCSignIn(w, r, err)
		return
	}
	token, err := store.StartExternalBrowserSession(r.Context(), h.system, h.deps, principal.UserID)
	if err != nil {
		h.log.ErrorContext(r.Context(), "starting the browser session failed", "error", err)
		redirectWithOIDCError(w, r, oidcSignInFailed)
		return
	}
	h.startSessionCookie(w, token)
	http.Redirect(w, r, appRoot, http.StatusSeeOther)
}

func (h *host) refuseOIDCSignIn(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrExternalAccessDenied) {
		h.log.WarnContext(r.Context(), "oidc sign-in refused", "error", err)
		redirectWithOIDCError(w, r, oidcAccessRefused)
		return
	}
	h.log.ErrorContext(r.Context(), "oidc sign-in failed", "error", err)
	redirectWithOIDCError(w, r, oidcSignInFailed)
}

func oidcCodeFor(err error) string {
	switch {
	case errors.Is(err, identity.ErrStateMismatch):
		return oidcInvalidState
	case errors.Is(err, identity.ErrProviderDenied):
		return oidcProviderDenied
	default:
		return oidcSignInFailed
	}
}

func (h *host) signOutOIDC(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(h.deps.Endpoints.SessionCookie.Name); err == nil {
		err := store.SignOutEverywhere(r.Context(), h.system, h.deps, cookie.Value)
		if err != nil && !errors.Is(err, store.ErrCredentialRejected) {
			h.log.ErrorContext(r.Context(), "ending browser sessions failed", "error", err)
		}
	}
	h.clearSessionCookie(w)
	destination := h.signIn.SignOutURL(h.deps.Endpoints.Issuer + appRoot)
	if destination == "" {
		destination = appRoot
	}
	writeJSON(w, http.StatusOK, signOutResponse{Location: destination})
}

type signOutResponse struct {
	Location string `json:"location"`
}

func redirectWithOIDCError(w http.ResponseWriter, r *http.Request, code string) {
	target := url.URL{Path: appRoot, RawQuery: url.Values{oidcErrorParameter: {code}}.Encode()}
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
}

func (h *host) oidcMCPAuthenticated(metadataURL string) func(http.Handler) http.Handler {
	options := &auth.RequireBearerTokenOptions{ResourceMetadataURL: metadataURL}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			info, err := h.accessTokenInfo(r)
			if errors.Is(err, store.ErrExternalIdentityUnknown) {
				http.Error(w, oidcUnknownIdentity, http.StatusForbidden)
				return
			}
			verified := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) { return info, err }
			auth.RequireBearerToken(verified, options)(next).ServeHTTP(w, r)
		})
	}
}

func (h *host) accessTokenInfo(r *http.Request) (*auth.TokenInfo, error) {
	verified, err := h.verifiedIdentity(r)
	if err != nil {
		return nil, h.mcpRefusal(r, err)
	}
	principal, err := store.SignInKnownExternal(r.Context(), h.system, h.deps, verified, store.SurfaceMCP)
	if err != nil {
		return nil, h.mcpRefusal(r, err)
	}
	return TokenInfoFor(principal, verified.ValidUntil), nil
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/oidc"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	appRoot             = "/"
	oidcErrorParameter  = "sso_error"
	oidcInvalidState    = "invalid_state"
	oidcProviderDenied  = "provider_denied"
	oidcAccessRefused   = "access_refused"
	oidcSignInFailed    = "sign_in_failed"
	oidcFlowCookieName  = "nabu_oidc_flow"
	oidcSecurePrefix    = "__Host-"
	oidcFlowCookieLimit = 600
	oidcUnknownIdentity = "sign in to nabu in the browser first"
)

type BrowserSignIn interface {
	Begin() (string, oidc.Flow, error)
	Complete(ctx context.Context, flow oidc.Flow, response url.Values) (store.ExternalIdentity, error)
	EndSessionURL(returnTo string) string
}

func (h *host) mountOIDC(mux *http.ServeMux) {
	mux.Handle("GET "+config.OIDCStartPath, h.anonymous.throttle(http.HandlerFunc(h.startOIDC)))
	mux.Handle("GET "+config.OIDCCallbackPath, h.anonymous.throttle(http.HandlerFunc(h.finishOIDC)))
	mux.Handle("POST "+config.OIDCSignOutPath, h.requireOwnOrigin(http.HandlerFunc(h.signOutOIDC)))
}

func (h *host) startOIDC(w http.ResponseWriter, r *http.Request) {
	location, flow, err := h.signIn.Begin()
	if err == nil {
		err = h.holdFlow(w, flow)
	}
	if err != nil {
		h.log.ErrorContext(r.Context(), "starting the oidc sign-in failed", "error", err)
		redirectWithOIDCError(w, r, oidcSignInFailed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (h *host) finishOIDC(w http.ResponseWriter, r *http.Request) {
	flow, err := h.releaseFlow(w, r)
	if err != nil {
		redirectWithOIDCError(w, r, oidcInvalidState)
		return
	}
	identity, err := h.signIn.Complete(r.Context(), flow, r.URL.Query())
	if err != nil {
		h.log.WarnContext(r.Context(), "oidc sign-in was not completed", "error", err)
		redirectWithOIDCError(w, r, oidcCodeFor(err))
		return
	}
	principal, err := store.SignInExternal(r.Context(), h.system, h.deps, identity, store.SurfaceAPI)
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
	case errors.Is(err, oidc.ErrStateMismatch):
		return oidcInvalidState
	case errors.Is(err, oidc.ErrProviderDenied):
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
	destination := h.signIn.EndSessionURL(h.deps.Endpoints.Issuer + appRoot)
	if destination == "" {
		destination = appRoot
	}
	writeJSON(w, http.StatusOK, signOutResponse{Location: destination})
}

type signOutResponse struct {
	Location string `json:"location"`
}

func (h *host) holdFlow(w http.ResponseWriter, flow oidc.Flow) error {
	sealed, err := flow.Seal(h.deps.Sealer)
	if err != nil {
		return err
	}
	h.writeFlowCookie(w, sealed, oidcFlowCookieLimit)
	return nil
}

func (h *host) releaseFlow(w http.ResponseWriter, r *http.Request) (oidc.Flow, error) {
	h.writeFlowCookie(w, "", -1)
	cookie, err := r.Cookie(h.flowCookieName())
	if err != nil {
		return oidc.Flow{}, oidc.ErrFlowInvalid
	}
	return oidc.OpenFlow(h.deps.Sealer, cookie.Value, h.deps.Now())
}

func (h *host) flowCookieName() string {
	if h.deps.Endpoints.SessionCookie.Secure {
		return oidcSecurePrefix + oidcFlowCookieName
	}
	return oidcFlowCookieName
}

func (h *host) writeFlowCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.flowCookieName(),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.deps.Endpoints.SessionCookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Cache-Control", "no-store")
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
	raw, ok := bearerValue(r.Header.Get("Authorization"))
	if !ok {
		return nil, auth.ErrInvalidToken
	}
	identity, err := h.assertions.Verify(r.Context(), raw)
	if err != nil {
		return nil, auth.ErrInvalidToken
	}
	principal, err := store.SignInKnownExternal(r.Context(), h.system, h.deps, identity, store.SurfaceMCP)
	switch {
	case err == nil:
		return TokenInfoFor(principal, identity.ValidUntil), nil
	case errors.Is(err, store.ErrExternalAccessDenied):
		return nil, auth.ErrInvalidToken
	case errors.Is(err, store.ErrExternalIdentityUnknown):
		return nil, err
	default:
		h.log.ErrorContext(r.Context(), "verify mcp access token", "error", err)
		return nil, errAssertionsUnavailable
	}
}

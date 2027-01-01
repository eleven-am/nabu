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
	// appRoot is where the browser lands after sign-in. The oidc codes are the
	// sso_error values the UI is sent back with when sign-in fails; oidcUnknownIdentity
	// is the message of the 403 shown to an MCP client whose identity has not yet
	// signed in through the browser.
	appRoot             = "/"
	oidcErrorParameter  = "sso_error"
	oidcInvalidState    = "invalid_state"
	oidcProviderDenied  = "provider_denied"
	oidcAccessRefused   = "access_refused"
	oidcSignInFailed    = "sign_in_failed"
	oidcUnknownIdentity = "sign in to nabu in the browser first"
)

// BrowserSignIn is the OIDC browser flow: SignIn redirects the browser to the
// identity provider, Complete handles its return and yields the verified
// external identity, and SignOutURL gives the provider's sign-out address ("" when it has none).
type BrowserSignIn interface {
	SignIn(w http.ResponseWriter, r *http.Request) error
	Complete(w http.ResponseWriter, r *http.Request) (store.ExternalIdentity, error)
	SignOutURL(returnTo string) string
}

// mountOIDC mounts the OIDC routes: GET start and GET callback (rate limited as
// anonymous), and POST sign-out (own origin only).
func (h *host) mountOIDC(mux *http.ServeMux) {
	mux.Handle("GET "+config.OIDCStartPath, h.anonymous.throttle(http.HandlerFunc(h.startOIDC)))
	mux.Handle("GET "+config.OIDCCallbackPath, h.anonymous.throttle(http.HandlerFunc(h.finishOIDC)))
	mux.Handle("POST "+config.OIDCSignOutPath, h.requireOwnOrigin(http.HandlerFunc(h.signOutOIDC)))
}

// startOIDC handles the OIDC start route: it hands the request to the sign-in
// flow, which redirects to the provider. A failure is logged and the browser is
// redirected to the UI with sso_error=sign_in_failed.
func (h *host) startOIDC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.signIn.SignIn(w, r); err != nil {
		h.log.ErrorContext(r.Context(), "starting the oidc sign-in failed", "error", err)
		redirectWithOIDCError(w, r, oidcSignInFailed)
	}
}

// finishOIDC handles the OIDC callback. It completes the provider flow, signs the
// verified identity in through the store, starts a browser session and redirects
// to the UI with the session cookie set. Every failure redirects to the UI with an
// sso_error code instead of showing an error page.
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

// refuseOIDCSignIn redirects with access_refused when the identity is not
// allowed in, and with sign_in_failed (after logging) for any other error.
func (h *host) refuseOIDCSignIn(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrExternalAccessDenied) {
		h.log.WarnContext(r.Context(), "oidc sign-in refused", "error", err)
		redirectWithOIDCError(w, r, oidcAccessRefused)
		return
	}
	h.log.ErrorContext(r.Context(), "oidc sign-in failed", "error", err)
	redirectWithOIDCError(w, r, oidcSignInFailed)
}

// oidcCodeFor maps a failure of the provider flow to an sso_error code: invalid_state, provider_denied or sign_in_failed.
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

// signOutOIDC handles POST sign-out. It ends the user's browser sessions in the
// store, clears the cookie and answers 200 with {"location"}: the provider's
// sign-out address, or "/" when it has none. A failure to end the sessions is logged only.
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

// signOutResponse is the JSON body of the OIDC sign-out: where the browser goes next.
type signOutResponse struct {
	Location string `json:"location"`
}

// redirectWithOIDCError redirects (303) to the UI root with the sso_error code.
func redirectWithOIDCError(w http.ResponseWriter, r *http.Request, code string) {
	target := url.URL{Path: appRoot, RawQuery: url.Values{oidcErrorParameter: {code}}.Encode()}
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
}

// oidcMCPAuthenticated returns the MCP middleware of OIDC mode. It verifies the
// provider's access token on the request and signs a known identity in for the MCP
// surface; an identity that never signed in through the browser gets 403. A
// missing, invalid or rejected token gets the bearer middleware's 401 with a
// pointer to the metadata; when verification is unavailable the error is not an
// invalid-token error and the SDK middleware answers 500.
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

// accessTokenInfo verifies the request's access token, maps it to an existing
// user (without creating one) and returns the MCP token record, valid until the token expires.
func (h *host) accessTokenInfo(r *http.Request) (*auth.TokenInfo, error) {
	verified, err := h.verifiedIdentity(r)
	if err != nil {
		return nil, h.mcpRefusal(r, err)
	}
	principal, err := store.SignInKnownExternal(r.Context(), h.system, h.deps, verified, store.SurfaceMCP)
	if err != nil {
		return nil, h.mcpRefusal(r, err)
	}
	bearer, _ := bearerValue(r.Header.Get("Authorization"))
	return TokenInfoFor(principal.WithMCPBearer(bearer), verified.ValidUntil), nil
}

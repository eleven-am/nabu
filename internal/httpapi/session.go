package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	// SessionPath is the route of the built-in browser session: POST logs in,
	// DELETE logs out.
	SessionPath = "/v1/session"
	// SignUpPath is the route (POST) that registers an account and starts a session.
	SignUpPath = "/v1/signup"

	// invalidCredentials is the refusal reason that maps to HTTP 401.
	invalidCredentials = golem.Reason("INVALID_CREDENTIALS")
)

// sessionRequest is the JSON body of a login.
type sessionRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// signUpRequest is the JSON body of a sign-up; the invite code is optional.
type signUpRequest struct {
	Email      string `json:"email"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	InviteCode string `json:"inviteCode"`
}

// mountSession mounts the built-in session routes. Each requires the
// application's own origin; login and sign-up are also rate limited as anonymous traffic.
func (h *host) mountSession(mux *http.ServeMux) {
	mux.Handle("POST "+SessionPath, h.requireOwnOrigin(h.anonymous.throttle(http.HandlerFunc(h.logIn))))
	mux.Handle("POST "+SignUpPath, h.requireOwnOrigin(h.anonymous.throttle(http.HandlerFunc(h.signUp))))
	mux.Handle("DELETE "+SessionPath, h.requireOwnOrigin(http.HandlerFunc(h.logOut)))
}

// logIn handles POST /v1/session. It reads {username, password}, checks them with
// the store and, on success, sets the session cookie and answers 204. Bad
// credentials give 401, other invalid input 400, a malformed body 400, any other
// failure 500.
func (h *host) logIn(w http.ResponseWriter, r *http.Request) {
	var body sessionRequest
	if !decodeRequestBody(w, r, &body) {
		return
	}
	token, err := store.Login(r.Context(), h.system, store.LoginArgs{Username: body.Username, Password: body.Password})
	h.startSession(w, r, token, err)
}

// signUp handles POST /v1/signup. It reads {email, username, password, inviteCode},
// creates the account through the store and, on success, sets the session cookie
// and answers 204. Invalid input gives 400, a malformed body 400, any other failure 500.
func (h *host) signUp(w http.ResponseWriter, r *http.Request) {
	var body signUpRequest
	if !decodeRequestBody(w, r, &body) {
		return
	}
	args := store.SignUpArgs{Email: body.Email, Username: body.Username, Password: body.Password}
	if body.InviteCode != "" {
		args.InviteCode = golem.InputValueOf(body.InviteCode)
	}
	token, err := store.SignUp(r.Context(), h.system, args)
	h.startSession(w, r, token, err)
}

// logOut handles DELETE /v1/session. It clears the session cookie, ends the
// user's browser sessions in the store when the cookie names a valid one, and
// answers 204; a failure to end them is logged and answered 500.
func (h *host) logOut(w http.ResponseWriter, r *http.Request) {
	h.clearSessionCookie(w)
	if cookie, err := r.Cookie(h.deps.Endpoints.SessionCookie.Name); err == nil {
		err := store.SignOutEverywhere(r.Context(), h.system, h.deps, cookie.Value)
		if err != nil && !errors.Is(err, store.ErrCredentialRejected) {
			h.log.ErrorContext(r.Context(), "ending browser sessions failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// startSession finishes a login or sign-up: a failure is answered by failRequest;
// otherwise the session cookie is set and 204 returned.
func (h *host) startSession(w http.ResponseWriter, r *http.Request, token store.AccessToken, err error) {
	if err != nil {
		h.failRequest(w, r, err)
		return
	}
	h.startSessionCookie(w, token)
	w.WriteHeader(http.StatusNoContent)
}

// renewSession re-issues the session cookie when the store says the browser
// session is due for renewal; a failure is logged and the request continues.
func (h *host) renewSession(w http.ResponseWriter, r *http.Request, principal store.Principal, credential store.Credential) {
	token, renewed, err := store.RenewBrowserSession(h.deps, principal, credential)
	if err != nil {
		h.log.ErrorContext(r.Context(), "renewing the browser session failed", "error", err)
		return
	}
	if renewed {
		h.startSessionCookie(w, token)
	}
}

// startSessionCookie sets the session cookie to the token for the standard session lifetime.
func (h *host) startSessionCookie(w http.ResponseWriter, token store.AccessToken) {
	h.writeSessionCookie(w, token.Token, int(config.SessionCookieLifetime/time.Second))
}

// clearSessionCookie expires the session cookie.
func (h *host) clearSessionCookie(w http.ResponseWriter) {
	h.writeSessionCookie(w, "", -1)
}

// writeSessionCookie sets the session cookie: HttpOnly, SameSite=Strict, path
// "/", Secure as configured, and the response marked no-store.
func (h *host) writeSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	cookie := h.deps.Endpoints.SessionCookie
	http.SetCookie(w, &http.Cookie{
		Name:     cookie.Name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   cookie.Secure,
		SameSite: http.SameSiteStrictMode,
	})
	w.Header().Set("Cache-Control", "no-store")
}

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
	SessionPath = "/v1/session"
	SignUpPath  = "/v1/signup"

	invalidCredentials = golem.Reason("INVALID_CREDENTIALS")
)

type sessionRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type signUpRequest struct {
	Email      string `json:"email"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	InviteCode string `json:"inviteCode"`
}

func (h *host) mountSession(mux *http.ServeMux) {
	mux.Handle("POST "+SessionPath, h.requireOwnOrigin(h.anonymous.throttle(http.HandlerFunc(h.logIn))))
	mux.Handle("POST "+SignUpPath, h.requireOwnOrigin(h.anonymous.throttle(http.HandlerFunc(h.signUp))))
	mux.Handle("DELETE "+SessionPath, h.requireOwnOrigin(http.HandlerFunc(h.logOut)))
}

func (h *host) logIn(w http.ResponseWriter, r *http.Request) {
	var body sessionRequest
	if !decodeRequestBody(w, r, &body) {
		return
	}
	caller, err := h.app.ForPrincipal(r.Context(), store.Principal{})
	if err != nil {
		h.failRequest(w, r, err)
		return
	}
	token, err := store.Mutate(r.Context(), caller, store.Login, store.LoginArgs{Username: body.Username, Password: body.Password})
	h.startSession(w, r, token, err)
}

func (h *host) signUp(w http.ResponseWriter, r *http.Request) {
	var body signUpRequest
	if !decodeRequestBody(w, r, &body) {
		return
	}
	caller, err := h.app.ForPrincipal(r.Context(), store.Principal{})
	if err != nil {
		h.failRequest(w, r, err)
		return
	}
	args := store.SignUpArgs{Email: body.Email, Username: body.Username, Password: body.Password}
	if body.InviteCode != "" {
		args.InviteCode = golem.InputValueOf(body.InviteCode)
	}
	token, err := store.Mutate(r.Context(), caller, store.SignUp, args)
	h.startSession(w, r, token, err)
}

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

func (h *host) startSession(w http.ResponseWriter, r *http.Request, token store.AccessToken, err error) {
	if err != nil {
		h.failRequest(w, r, err)
		return
	}
	h.startSessionCookie(w, token)
	w.WriteHeader(http.StatusNoContent)
}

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

func (h *host) startSessionCookie(w http.ResponseWriter, token store.AccessToken) {
	h.writeSessionCookie(w, token.Token, int(config.SessionCookieLifetime/time.Second))
}

func (h *host) clearSessionCookie(w http.ResponseWriter) {
	h.writeSessionCookie(w, "", -1)
}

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

package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

// bankCallbackPage is the UI page that finishes a bank connection.
const bankCallbackPage = "/bank-callback"

// bankCallback is the JSON body posted by the UI: the state of the connection and the code the bank returned.
type bankCallback struct {
	State string `json:"state"`
	Code  string `json:"code"`
}

// mountBankCallback mounts the two halves of the bank authorisation return: GET
// (the bank's redirect) and POST (the UI completing the connection; own origin and a JWT credential required).
func (h *host) mountBankCallback(mux *http.ServeMux) {
	mux.HandleFunc("GET "+config.BankCallbackPath, h.returnFromBank)
	mux.Handle("POST "+config.BankCallbackPath, h.requireOwnOrigin(h.authenticated(store.CredentialJWT)(http.HandlerFunc(h.completeBankConnection))))
}

// returnFromBank handles the bank's redirect (GET). It carries state and code to
// the UI's bank-callback page with a 303 and takes no other action, so it needs no
// authentication.
func (h *host) returnFromBank(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page := url.URL{Path: bankCallbackPage, RawQuery: url.Values{"state": {query.Get("state")}, "code": {query.Get("code")}}.Encode()}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, page.String(), http.StatusSeeOther)
}

// completeBankConnection handles POST on the callback route for the signed-in
// user. A state without a code releases the pending connection (the user came back
// without finishing) and is answered 400 CALLBACK_INCOMPLETE, as is a missing state.
// Otherwise the store completes the connection and the answer is 204; an unknown or
// expired state gives 400 CONNECTION_STATE_UNKNOWN, a connection started by another
// user 403 CONNECTION_OF_ANOTHER_USER, any other failure 500. An unauthenticated
// request gets 401.
func (h *host) completeBankConnection(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	if !principal.Authenticated {
		rejectCredential(w)
		return
	}
	var callback bankCallback
	if !decodeRequestBody(w, r, &callback) {
		return
	}
	if callback.State != "" && callback.Code == "" {
		if err := store.ReleasePendingConnection(r.Context(), h.system, principal.UserID, callback.State); err != nil {
			h.failRequest(w, r, err)
			return
		}
	}
	if callback.State == "" || callback.Code == "" {
		writeRequestFailure(w, http.StatusBadRequest, requestFailure{Code: string(golem.CodeBadUserInput), Reason: "CALLBACK_INCOMPLETE", Message: "The bank did not return to nabu with a finished connection. Start it again from nabu."})
		return
	}
	err := store.CompleteConnection(r.Context(), h.system, h.deps, principal.UserID, callback.State, callback.Code)
	switch {
	case err == nil:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrUnknownConnectionState):
		writeRequestFailure(w, http.StatusBadRequest, requestFailure{Code: string(golem.CodeBadUserInput), Reason: "CONNECTION_STATE_UNKNOWN", Message: "This bank connection has expired or was already finished. Start it again from nabu."})
	case errors.Is(err, store.ErrConnectionOfAnotherUser):
		writeRequestFailure(w, http.StatusForbidden, requestFailure{Code: string(golem.CodeBadUserInput), Reason: "CONNECTION_OF_ANOTHER_USER", Message: "This bank connection was started from another nabu account, so it was not added to yours."})
	default:
		h.failRequest(w, r, err)
	}
}

package oauth

import (
	"net/http"

	"github.com/eleven-am/nabu/internal/store"
)

// revoke handles POST /oauth/revoke. It requires a form-encoded body with a
// token and asks the store to revoke it, answering 200 on success; a missing
// token or wrong content type gives 400, a store failure 500. The store decides
// what an unknown token means; this handler does not authenticate the caller.
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r) || r.PostForm.Get("token") == "" {
		writeError(w, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if err := store.RevokeOAuthToken(r.Context(), s.system, s.deps, r.PostForm.Get("token")); err != nil {
		s.log.ErrorContext(r.Context(), "revoke oauth token", "error", err)
		writeError(w, http.StatusInternalServerError, errServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

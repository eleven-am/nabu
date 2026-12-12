package oauth

import (
	"net/http"

	"github.com/eleven-am/nabu/internal/store"
)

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

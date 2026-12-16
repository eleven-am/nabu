package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/eleven-am/golem/go/golem"
)

const maxRequestBodyBytes = 4096

type requestFailure struct {
	Code    string `json:"code"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

func decodeRequestBody(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		writeRequestFailure(w, http.StatusBadRequest, requestFailure{Code: "BAD_REQUEST", Message: "the request body is not valid"})
		return false
	}
	return true
}

func (h *host) failRequest(w http.ResponseWriter, r *http.Request, err error) {
	var refusal *golem.Error
	if errors.As(err, &refusal) && refusal.Code == golem.CodeBadUserInput {
		writeRequestFailure(w, refusalStatus(refusal), requestFailure{Code: string(refusal.Code), Reason: string(refusal.Reason), Message: refusal.Message})
		return
	}
	h.log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
	writeRequestFailure(w, http.StatusInternalServerError, requestFailure{Code: "INTERNAL", Message: "internal error"})
}

func refusalStatus(refusal *golem.Error) int {
	if refusal.Reason == invalidCredentials {
		return http.StatusUnauthorized
	}
	return http.StatusBadRequest
}

func writeRequestFailure(w http.ResponseWriter, status int, failure requestFailure) {
	writeJSON(w, status, failure)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

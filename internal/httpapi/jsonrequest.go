package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/eleven-am/golem/go/golem"
)

// maxRequestBodyBytes limits the size of a JSON request body.
const maxRequestBodyBytes = 4096

// requestFailure is the JSON error body: a code, an optional reason and a message.
type requestFailure struct {
	Code    string `json:"code"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

// decodeRequestBody reads a JSON body of at most 4096 bytes into into, rejecting
// unknown fields. On failure it answers 400 BAD_REQUEST and returns false.
func decodeRequestBody(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		writeRequestFailure(w, http.StatusBadRequest, requestFailure{Code: "BAD_REQUEST", Message: "the request body is not valid"})
		return false
	}
	return true
}

// failRequest answers a failed operation. A bad-user-input refusal is returned
// to the client (401 for invalid credentials, otherwise 400) with its reason and
// message; any other error is logged and answered 500 "internal error".
func (h *host) failRequest(w http.ResponseWriter, r *http.Request, err error) {
	var refusal *golem.Error
	if errors.As(err, &refusal) && refusal.Code == golem.CodeBadUserInput {
		writeRequestFailure(w, refusalStatus(refusal), requestFailure{Code: string(refusal.Code), Reason: string(refusal.Reason), Message: refusal.Message})
		return
	}
	h.log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
	writeRequestFailure(w, http.StatusInternalServerError, requestFailure{Code: "INTERNAL", Message: "internal error"})
}

// refusalStatus is 401 for the invalid-credentials reason and 400 for any other refusal.
func refusalStatus(refusal *golem.Error) int {
	if refusal.Reason == invalidCredentials {
		return http.StatusUnauthorized
	}
	return http.StatusBadRequest
}

// writeRequestFailure writes failure as a JSON error response.
func writeRequestFailure(w http.ResponseWriter, status int, failure requestFailure) {
	writeJSON(w, status, failure)
}

// writeJSON writes body as JSON with the given status.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

package oauth

import (
	"encoding/json"
	"net/http"
)

// errorCode is an OAuth error code as sent to clients.
type errorCode string

const (
	errInvalidRequest          errorCode = "invalid_request"
	errInvalidClient           errorCode = "invalid_client"
	errInvalidGrant            errorCode = "invalid_grant"
	errInvalidScope            errorCode = "invalid_scope"
	errInvalidTarget           errorCode = "invalid_target"
	errUnsupportedGrantType    errorCode = "unsupported_grant_type"
	errUnsupportedResponseType errorCode = "unsupported_response_type"
	errAccessDenied            errorCode = "access_denied"
	errServerError             errorCode = "server_error"
	errTemporarilyUnavailable  errorCode = "temporarily_unavailable"
	errInvalidRedirectURI      errorCode = "invalid_redirect_uri"
	errInvalidClientMetadata   errorCode = "invalid_client_metadata"
)

// errorDescriptions gives the fixed description sent with each error code.
var errorDescriptions = map[errorCode]string{
	errInvalidRequest:          "The request is missing a parameter or has an invalid parameter.",
	errInvalidClient:           "Client authentication is not supported.",
	errInvalidGrant:            "The grant is invalid, expired or already used.",
	errInvalidScope:            "The requested scope is invalid or exceeds the granted scope.",
	errInvalidTarget:           "The requested resource is not served by this authorization server.",
	errUnsupportedGrantType:    "The grant type is not supported.",
	errUnsupportedResponseType: "Only the authorization code response type is supported.",
	errAccessDenied:            "The user denied the request.",
	errServerError:             "The server could not complete the request.",
	errTemporarilyUnavailable:  "The server is temporarily unable to handle the request.",
	errInvalidRedirectURI:      "A redirect URI is not acceptable.",
	errInvalidClientMetadata:   "The client metadata is not acceptable.",
}

// errorBody is the JSON error response.
type errorBody struct {
	Error       errorCode `json:"error"`
	Description string    `json:"error_description"`
}

// writeJSON writes body as JSON with the given status, marked not to be cached.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError writes an OAuth error response with the code's standard description.
func writeError(w http.ResponseWriter, status int, code errorCode) {
	writeJSON(w, status, errorBody{Error: code, Description: errorDescriptions[code]})
}

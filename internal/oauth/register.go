package oauth

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	// maxRequestBytes limits a registration body; authMethodNone is the only token endpoint authentication method.
	maxRequestBytes = 64 << 10
	authMethodNone  = "none"
)

var (
	// The grant and response types a registering client may ask for.
	supportedGrantTypes    = []string{"authorization_code", "refresh_token"}
	supportedResponseTypes = []string{"code"}
)

// register handles POST /oauth/register (dynamic client registration). It reads
// the client metadata (at most 64 KiB), refuses unacceptable metadata with 400,
// registers a public client through the store and answers 201 with the client id
// and the metadata as registered. The store's registration limit gives 503, any
// other failure 500.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var metadata oauthex.ClientRegistrationMetadata
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	if err := json.NewDecoder(r.Body).Decode(&metadata); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidClientMetadata)
		return
	}
	if refusal, ok := refuseRegistration(metadata); ok {
		writeError(w, http.StatusBadRequest, refusal)
		return
	}
	client, err := store.RegisterDynamicOAuthClient(r.Context(), s.system, s.deps, store.DynamicOAuthClient{Name: metadata.ClientName, RedirectURIs: metadata.RedirectURIs})
	if errors.Is(err, store.ErrOAuthRegistrationLimit) {
		writeError(w, http.StatusServiceUnavailable, errTemporarilyUnavailable)
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "register oauth client", "error", err)
		writeError(w, http.StatusInternalServerError, errServerError)
		return
	}
	writeJSON(w, http.StatusCreated, &oauthex.ClientRegistrationResponse{
		ClientRegistrationMetadata: registeredMetadata(metadata, client),
		ClientID:                   client.ClientID,
		ClientIDIssuedAt:           s.deps.Now(),
	})
}

// refuseRegistration checks registration metadata and returns the error code of
// the first problem: unacceptable redirect URIs, an over-long name, an
// authentication method other than none, or unsupported grant or response types.
func refuseRegistration(metadata oauthex.ClientRegistrationMetadata) (errorCode, bool) {
	switch {
	case !validRedirectURIs(metadata.RedirectURIs):
		return errInvalidRedirectURI, true
	case len([]rune(metadata.ClientName)) > maxClientNameLen:
		return errInvalidClientMetadata, true
	case metadata.TokenEndpointAuthMethod != "" && metadata.TokenEndpointAuthMethod != authMethodNone:
		return errInvalidClientMetadata, true
	case !subsetOf(metadata.GrantTypes, supportedGrantTypes), !subsetOf(metadata.ResponseTypes, supportedResponseTypes):
		return errInvalidClientMetadata, true
	}
	return "", false
}

// subsetOf reports whether every requested value is supported.
func subsetOf(requested, supported []string) bool {
	for _, value := range requested {
		if !slices.Contains(supported, value) {
			return false
		}
	}
	return true
}

// registeredMetadata is the metadata returned to a newly registered client; grant
// types default to authorization_code and no client secret is issued.
func registeredMetadata(requested oauthex.ClientRegistrationMetadata, client store.OAuthClientInfo) oauthex.ClientRegistrationMetadata {
	grantTypes := requested.GrantTypes
	if len(grantTypes) == 0 {
		grantTypes = []string{"authorization_code"}
	}
	return oauthex.ClientRegistrationMetadata{
		RedirectURIs:            client.RedirectURIs,
		TokenEndpointAuthMethod: authMethodNone,
		GrantTypes:              grantTypes,
		ResponseTypes:           supportedResponseTypes,
		ClientName:              client.Name,
	}
}

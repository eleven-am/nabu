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
	maxRequestBytes = 64 << 10
	authMethodNone  = "none"
)

var (
	supportedGrantTypes    = []string{"authorization_code", "refresh_token"}
	supportedResponseTypes = []string{"code"}
)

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

func subsetOf(requested, supported []string) bool {
	for _, value := range requested {
		if !slices.Contains(supported, value) {
			return false
		}
	}
	return true
}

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

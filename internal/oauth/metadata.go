package oauth

import (
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// metadataDocument builds the authorization server metadata: endpoints, the code
// response type, authorization_code and refresh_token grants, PKCE S256, no client
// authentication, client ID metadata documents and the iss response parameter.
func (s *Server) metadataDocument() *oauthex.AuthServerMeta {
	return &oauthex.AuthServerMeta{
		Issuer:                                     s.deps.Endpoints.Issuer,
		AuthorizationEndpoint:                      s.endpoint(authorizePath),
		TokenEndpoint:                              s.endpoint(tokenPath),
		RegistrationEndpoint:                       s.endpoint(registerPath),
		RevocationEndpoint:                         s.endpoint(revokePath),
		ScopesSupported:                            supportedScopes(),
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:              []string{"S256"},
		TokenEndpointAuthMethodsSupported:          []string{"none"},
		RevocationEndpointAuthMethodsSupported:     []string{"none"},
		ClientIDMetadataDocumentSupported:          true,
		AuthorizationResponseIssParameterSupported: true,
	}
}

// metadata serves the authorization server metadata as JSON (GET), and answers
// the CORS preflight (OPTIONS) with 204. Any origin may read it.
func (s *Server) metadata(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.metadataDocument())
}

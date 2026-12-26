package identity_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/secrets"
)

const (
	providerPath = "/application/o/nabu"
	publishedKey = `{"keys":[{"kty":"RSA","alg":"RS256","use":"sig","kid":"k","n":"sXchDaQebHnPiGvyDOAT4saGEUetSyo9MKLOoWFsueri23bOdgWp4Dy1WlUzewbgBHod5pcM9H95GQRV3JDXboIRROSBigeC5yjU1hGzHHyXss8UDprecbAYxknTcQkhslANGRUZmdTOQ5qTRsLAt6BTYuyvVRdhS8exSZEy_c4gs_7svlJJQ4H9_NxsiIoLwAEk7-Q3UXERGYw_75IDrGA84-lA_-Ct4eTlXHBIY2EaV7t7LjJaynVJCpkv4LKjTTAumiGUIuQhrNhZLuF_RJLqHpM2kgWFLU7-VTdL1VbC2tejvcI2BlMkEpk1BzBZI0KQB0GaDWFLN-aEAw3vRw","e":"AQAB"}]}`
)

func provider(t *testing.T, issuerPath, keysPath string) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	issuer := server.URL + issuerPath
	mux.HandleFunc("GET "+providerPath+"/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": issuer, "jwks_uri": server.URL + keysPath,
			"authorization_endpoint": server.URL + "/authorize", "token_endpoint": server.URL + "/token",
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(publishedKey))
	})
	return server, issuer
}

func openBoth(t *testing.T, server *httptest.Server, issuer string) (gate, party error) {
	t.Helper()
	proxy := isisProxyAt(issuer)
	_, gate = identity.OpenGate(t.Context(), gateConfig(config.ProfileIsis, proxy), server.Client(), clock)
	sealer, err := secrets.NewSealer(make([]byte, 32))
	require.NoError(t, err)
	settings := config.OIDC{Issuer: issuer, ClientID: clientID, ClientSecret: "secret", Scopes: []string{"openid"}, GroupsClaim: []string{"groups"}, RedirectURL: redirectURL}
	_, party = identity.OpenRelyingParty(t.Context(), config.ProfileIsis, settings, resourceURI, sealer, server.Client(), clock)
	return gate, party
}

func TestAnIssuerEndingInASlashIsDiscovered(t *testing.T) {
	server, issuer := provider(t, providerPath+"/", "/jwks")

	gate, party := openBoth(t, server, issuer)

	require.NoError(t, gate)
	require.NoError(t, party)
}

func TestUnreadableSigningKeysStopTheStart(t *testing.T) {
	server, issuer := provider(t, providerPath, "/missing")

	gate, party := openBoth(t, server, issuer)

	require.ErrorIs(t, gate, identity.ErrUnavailable)
	require.ErrorIs(t, party, identity.ErrUnavailable)
}

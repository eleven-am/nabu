package identity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	isis "github.com/eleven-am/isis-sdk/go"
	"github.com/eleven-am/isis-sdk/go/isistest"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	clientID    = "nabu-client"
	redirectURL = "https://nabu.test/v1/auth/oidc/callback"
	resourceURI = "https://nabu.test/mcp"
)

func openParty(t *testing.T, issuer *isistest.Server) *identity.RelyingParty {
	t.Helper()
	return openPartyWith(t, issuer, config.ProfileIsis, partySettings(issuer))
}

func partySettings(issuer *isistest.Server) config.OIDC {
	return config.OIDC{Issuer: issuer.URL(), ClientID: clientID, ClientSecret: "secret", Scopes: []string{"openid", "email", "groups"}, GroupsClaim: []string{"groups"}, RedirectURL: redirectURL}
}

func openPartyWith(t *testing.T, issuer *isistest.Server, profile config.AuthProfile, settings config.OIDC) *identity.RelyingParty {
	t.Helper()
	issuer.RegisterClient(isistest.Client{ID: clientID, Secret: "secret", RedirectURI: redirectURL})
	sealer, err := secrets.NewSealer(make([]byte, 32))
	require.NoError(t, err)
	party, err := identity.OpenRelyingParty(t.Context(), profile, settings, resourceURI, sealer, issuer.HTTPClient(), clock)
	require.NoError(t, err)
	return party
}

func TestASignInAtAnIssuerEndingInASlashKeepsTheIssuerAsWritten(t *testing.T) {
	issuer := isistest.NewServer(t, isistest.WithClock(clock), isistest.WithIssuerPath("/application/o/nabu/"))

	signedIn := signIn(t, issuer, openParty(t, issuer), isistest.Login{Subject: "user-1", SessionID: "s"})

	require.Equal(t, issuer.URL(), signedIn.Issuer)
}

func TestAPublicClientSignsInWithoutASecret(t *testing.T) {
	issuer := newIssuer(t)
	settings := partySettings(issuer)
	settings.ClientSecret = ""
	party := openPartyWith(t, issuer, config.ProfileIsis, settings)

	start := httptest.NewRecorder()
	require.NoError(t, party.SignIn(start, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/start", nil)))

	require.Contains(t, start.Header().Get("Location"), "code_challenge_method=S256")
}

func TestTheStandardProfileAcceptsTheListedAccessTokenTypes(t *testing.T) {
	issuer := newIssuer(t)
	settings := partySettings(issuer)
	verify := func(party *identity.RelyingParty) error {
		request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/mcp", nil)
		request.Header.Set("Authorization", "Bearer "+issuer.Sign("JWT", claimsOf(issuer, map[string]any{"aud": resourceURI})))
		_, err := party.Verify(request)
		return err
	}

	require.Error(t, verify(openPartyWith(t, issuer, config.ProfileStandard, settings)))
	settings.AccessTokenTypes = []string{"at+jwt", "JWT"}
	require.NoError(t, verify(openPartyWith(t, issuer, config.ProfileStandard, settings)))
}

func signIn(t *testing.T, issuer *isistest.Server, party *identity.RelyingParty, login isistest.Login) store.ExternalIdentity {
	t.Helper()
	start := httptest.NewRecorder()
	require.NoError(t, party.SignIn(start, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/start", nil)))
	callback := httptest.NewRequestWithContext(context.Background(), http.MethodGet, issuer.Authorize(start.Header().Get("Location"), login), nil)
	for _, cookie := range start.Result().Cookies() {
		callback.AddCookie(cookie)
	}
	signedIn, err := party.Complete(httptest.NewRecorder(), callback)
	require.NoError(t, err)
	return signedIn
}

func TestASignInIsABrowserSessionThatStatesItsGroups(t *testing.T) {
	issuer := newIssuer(t)
	party := openParty(t, issuer)

	signedIn := signIn(t, issuer, party, isistest.Login{Subject: "user-1", SessionID: "s", Email: "ada@example.test", EmailVerified: true})

	require.Equal(t, issuer.URL(), signedIn.Issuer)
	require.Equal(t, "user-1", signedIn.Subject)
	require.Equal(t, "ada@example.test", signedIn.Email)
	require.True(t, signedIn.EmailVerified)
	require.True(t, signedIn.BrowserSession)
	require.True(t, signedIn.GroupsStated)
	require.Empty(t, signedIn.Groups)
}

func TestTheSignOutURLNamesTheClientAndTheReturnAddress(t *testing.T) {
	issuer := newIssuer(t)

	location := openParty(t, issuer).SignOutURL("https://nabu.test/")

	require.Equal(t, issuer.URL()+"/oauth2/logout?client_id=nabu-client&post_logout_redirect_uri=https%3A%2F%2Fnabu.test%2F", location)
}

func TestAnAccessTokenForTheResourceIsAScopedIdentity(t *testing.T) {
	issuer := newIssuer(t)
	party := openParty(t, issuer)
	caller := isis.Caller{Subject: "user-1", Kind: isis.SubjectUser, Scopes: []string{"nabu:read"}}
	verify := func(token string) (store.ExternalIdentity, error) {
		request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/mcp", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		return party.Verify(request)
	}

	verified, err := verify(issuer.AccessToken(isistest.AccessToken{Resource: resourceURI, Caller: caller, Lifetime: time.Hour}))
	require.NoError(t, err)
	require.False(t, verified.BrowserSession)
	require.Equal(t, []string{"nabu:read"}, verified.Scopes)

	_, err = verify(issuer.AccessToken(isistest.AccessToken{Resource: "https://other.test/mcp", Caller: caller}))
	require.Error(t, err)
	withNonce := claimsOf(issuer, map[string]any{"aud": resourceURI, "nonce": "n"})
	_, err = verify(issuer.Sign(isistest.TypeAccessToken, withNonce))
	require.Error(t, err)
}

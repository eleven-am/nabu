package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	sdk "github.com/eleven-am/isis-sdk/go"
	"github.com/eleven-am/isis-sdk/go/isistest"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func newIsisProxyFixture(t *testing.T, auth config.Auth) (*fixture, *isistest.Server) {
	t.Helper()
	auth.Profile = config.ProfileIsis
	start := time.Now()
	issuer := isistest.NewServer(t, isistest.WithClock(func() time.Time { return start }))
	f := newFixtureWithStoreOptions(t, []storetest.Option{
		storetest.WithAuth(auth), storetest.WithClockStart(start),
	}, func(c *httpapi.Config) {
		c.Proxy = config.Proxy{
			Issuer: issuer.URL(), Audience: publicURL, AssertionHeader: config.IsisAssertionHeader,
			SocketLifetime: 10 * time.Minute,
		}
		c.TrustedProxies = trustedLoopback()
		cfg := config.Config{Auth: auth, Proxy: c.Proxy, Endpoints: c.Deps.Endpoints, TrustedProxies: c.TrustedProxies}
		gate, err := identity.OpenGate(t.Context(), cfg, issuer.HTTPClient(), c.Deps.Now)
		require.NoError(t, err)
		c.Assertions = gate
	})
	return f, issuer
}

func TestIsisGateSessionLinksAnExistingUser(t *testing.T) {
	const (
		email   = "ada@example.test"
		subject = "isis-user-1"
		path    = "/graphql"
	)
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	existing := f.env.AddUserWithEmail(t, "ada", store.RoleMember, email)
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: subject, Kind: sdk.SubjectUser, Credential: sdk.CredentialSession,
		Scopes: []string{auth.ReadScope}, Person: &sdk.Person{Email: email, EmailVerified: true},
	}, http.MethodPost, publicURL+path)

	response := f.send(http.MethodPost, path, map[string]string{config.IsisAssertionHeader: assertion}, f.graphQLBody(viewerQuery))

	requireAnswered(t, response)
	require.EqualValues(t, 1, countUsers(t, f))
	require.Equal(t, subject, userRow(t, f, existing.ID).subject)
}

func TestIsisGateClosesALiveConnectionAtTheCredentialDeadline(t *testing.T) {
	const timeRemaining = 5 * time.Second
	auth := proxyAuth()
	f, issuer := newIsisProxyFixture(t, auth)
	claims := issuer.StandardClaims(publicURL, time.Minute)
	claims["sub"] = "isis-user-1"
	claims["subject_type"] = string(sdk.SubjectUser)
	claims["credential"] = string(sdk.CredentialSession)
	claims["email"] = "ada@example.test"
	claims["scope"] = auth.ReadScope
	claims["htm"] = http.MethodGet
	claims["htu"] = publicURL + "/graphql"
	claims["credential_exp"] = f.env.Clock.Now().Add(timeRemaining - 30*time.Second).Unix()
	assertion := issuer.Sign(isistest.TypeAssertion, claims)
	server := newLiveServer(t, f)

	conn := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}, config.IsisAssertionHeader: {assertion}})

	require.Equal(t, "connection_ack", server.acknowledged(t, conn))
	require.Equal(t, liveUnauthenticated, closeCodeOf(t, conn, 10*time.Second))
}

func TestIsisGateRefusesALiveSessionWithoutTheRequiredGroup(t *testing.T) {
	auth := proxyAuth()
	auth.RequiredGroup = "nabu-members"
	f, issuer := newIsisProxyFixture(t, auth)
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "isis-user-1", Kind: sdk.SubjectUser, Credential: sdk.CredentialSession,
		Scopes: []string{auth.ReadScope}, Person: &sdk.Person{Email: "ada@example.test"},
	}, http.MethodGet, publicURL+"/graphql")
	server := newLiveServer(t, f)

	conn := server.dial(t, http.Header{"Origin": {publicURL}, "Host": {proxyHostHeader}, config.IsisAssertionHeader: {assertion}})

	require.Equal(t, liveUnauthenticated, server.initialise(t, conn))
	require.Zero(t, countUsers(t, f))
}

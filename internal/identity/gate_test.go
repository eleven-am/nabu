package identity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	sdk "github.com/eleven-am/isis-sdk/go"
	"github.com/eleven-am/isis-sdk/go/isistest"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	audience       = "https://nabu.test"
	graphQLPath    = "/graphql"
	isisHeader     = "X-Isis-Assertion"
	standardHeader = "X-Assertion"
)

var epoch = time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)

func clock() time.Time {
	return epoch
}

func newIssuer(t *testing.T) *isistest.Server {
	t.Helper()
	return isistest.NewServer(t, isistest.WithClock(clock))
}

func assertionClaims(issuer *isistest.Server, extra map[string]any) map[string]any {
	claims := map[string]any{"htm": http.MethodGet, "htu": audience + graphQLPath}
	for name, value := range extra {
		claims[name] = value
	}
	return claimsOf(issuer, claims)
}

func claimsOf(issuer *isistest.Server, extra map[string]any) map[string]any {
	claims := issuer.StandardClaims(audience, 5*time.Minute)
	for name, value := range map[string]any{
		"sub": "user-1", "subject_type": "user", "credential": "session",
		"email": "ada@example.test", "name": "Ada",
	} {
		claims[name] = value
	}
	for name, value := range extra {
		if value == nil {
			delete(claims, name)
			continue
		}
		claims[name] = value
	}
	return claims
}

func isisProxy(issuer *isistest.Server) config.Proxy {
	return isisProxyAt(issuer.URL())
}

func isisProxyAt(issuerURL string) config.Proxy {
	return config.Proxy{AssertionHeader: isisHeader, Issuer: issuerURL, Audience: audience, TokenType: isistest.TypeAssertion, GroupsClaim: []string{"groups"}}
}

func standardProxy(issuer *isistest.Server) config.Proxy {
	return config.Proxy{AssertionHeader: standardHeader, Issuer: issuer.URL(), Audience: audience, TokenType: "JWT", GroupsClaim: []string{"groups"}}
}

func openGate(t *testing.T, issuer *isistest.Server, profile config.AuthProfile, settings config.Proxy) *identity.Gate {
	t.Helper()
	gate, err := identity.OpenGate(t.Context(), gateConfig(profile, settings), issuer.HTTPClient(), clock)
	require.NoError(t, err)
	return gate
}

func gateConfig(profile config.AuthProfile, settings config.Proxy) config.Config {
	return config.Config{
		Auth:           config.Auth{Profile: profile},
		Proxy:          settings,
		Endpoints:      config.Endpoints{Origin: audience},
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
	}
}

func verify(gate *identity.Gate, header, assertion string) (store.ExternalIdentity, error) {
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, graphQLPath, nil)
	request.Header.Set(header, assertion)
	return gate.Verify(request)
}

func TestAGoodAssertionBecomesAnExternalIdentity(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))
	claims := assertionClaims(issuer, map[string]any{"groups": []string{"staff", "nabu-admins"}, "scope": "nabu:read nabu:write", "email_verified": true})

	verified, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, claims))

	require.NoError(t, err)
	require.Equal(t, issuer.URL(), verified.Issuer)
	require.Equal(t, "user-1", verified.Subject)
	require.Equal(t, "ada@example.test", verified.Email)
	require.True(t, verified.EmailVerified)
	require.Equal(t, "Ada", verified.Name)
	require.Equal(t, []string{"staff", "nabu-admins"}, verified.Groups)
	require.True(t, verified.GroupsStated)
	require.Equal(t, []string{"nabu:read", "nabu:write"}, verified.Scopes)
	require.True(t, verified.BrowserSession)
	require.False(t, verified.Machine)
	require.True(t, verified.ValidUntil.Equal(epoch.Add(5*time.Minute+30*time.Second)), "valid until %s", verified.ValidUntil)
}

func TestGateDistinguishesBrowserSessionsFromOtherCredentials(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))

	for credential, session := range map[string]bool{"session": true, "oauth": false, "user_key": false} {
		t.Run(credential, func(t *testing.T) {
			verified, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"credential": credential})))

			require.NoError(t, err)
			require.Equal(t, session, verified.BrowserSession)
			require.Empty(t, verified.Scopes)
		})
	}
}

func TestAnAbsentGroupsClaimIsNotStatedButAnEmptyOneIs(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))

	absent, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, nil)))
	require.NoError(t, err)
	empty, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"groups": []string{}})))
	require.NoError(t, err)

	require.False(t, absent.GroupsStated)
	require.True(t, empty.GroupsStated)
	require.Empty(t, empty.Groups)
}

func TestARejectedAssertionIsRefused(t *testing.T) {
	issuer := newIssuer(t)
	other := newIssuer(t)
	sign := func(extra map[string]any) string {
		return issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, extra))
	}
	cases := map[string]string{
		"a wrong audience":         sign(map[string]any{"aud": "https://elsewhere.test"}),
		"a wrong issuer":           sign(map[string]any{"iss": "https://other.test"}),
		"an expired assertion":     sign(map[string]any{"exp": epoch.Add(-time.Minute).Unix()}),
		"an assertion not yet due": sign(map[string]any{"nbf": epoch.Add(time.Minute).Unix()}),
		"no expiry":                sign(map[string]any{"exp": nil}),
		"no issue time":            sign(map[string]any{"iat": nil}),
		"no subject":               sign(map[string]any{"sub": nil}),
		"no subject type":          sign(map[string]any{"subject_type": nil}),
		"no credential":            sign(map[string]any{"credential": nil}),
		"no assertion ID":          sign(map[string]any{"jti": nil}),
		"no request method":        sign(map[string]any{"htm": nil}),
		"no request URL":           sign(map[string]any{"htu": nil}),
		"neither method nor URL":   sign(map[string]any{"htm": nil, "htu": nil}),
		"another request method":   sign(map[string]any{"htm": http.MethodPost}),
		"another request URL":      sign(map[string]any{"htu": audience + "/mcp"}),
		"groups that are text":     sign(map[string]any{"groups": "staff nabu-admins"}),
		"a bad signature":          other.Sign(isistest.TypeAssertion, assertionClaims(issuer, nil)),
		"an access token":          issuer.Sign(isistest.TypeAccessToken, assertionClaims(issuer, nil)),
		"not a token":              "garbage",
	}
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))

	for name, assertion := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := verify(gate, isisHeader, assertion)

			require.Error(t, err)
			require.NotErrorIs(t, err, identity.ErrUnavailable)
		})
	}
}

func TestAnAssertionFromAnUntrustedPeerDoesNotEstablishAnIdentity(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, graphQLPath, nil)
	request.RemoteAddr = "198.51.100.1:1234"
	request.Header.Set(isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, nil)))

	verified, err := gate.Verify(request)

	require.ErrorIs(t, err, sdk.ErrUntrustedSource)
	require.Empty(t, verified)
}

func TestAnAssertionCanBeUsedOnlyOnce(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))
	assertion := issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, nil))

	_, err := verify(gate, isisHeader, assertion)
	require.NoError(t, err)
	verified, err := verify(gate, isisHeader, assertion)
	require.Error(t, err)
	require.Empty(t, verified)
}

func TestAnAssertionUsesThePublicPathPrefixStrippedByTheProxy(t *testing.T) {
	const publicPrefix = "/finance"
	issuer := newIssuer(t)
	cfg := gateConfig(config.ProfileIsis, isisProxy(issuer))
	cfg.Endpoints = config.NewEndpoints(audience + publicPrefix)
	gate, err := identity.OpenGate(t.Context(), cfg, issuer.HTTPClient(), clock)
	require.NoError(t, err)
	claims := assertionClaims(issuer, map[string]any{"htu": audience + publicPrefix + graphQLPath})

	verified, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, claims))

	require.NoError(t, err)
	require.Equal(t, "user-1", verified.Subject)
}

func TestTheGateRefusesAnUnnormalizedPublicPathWithATrailingSlash(t *testing.T) {
	issuer := newIssuer(t)
	cfg := gateConfig(config.ProfileIsis, isisProxy(issuer))
	cfg.Endpoints = config.NewEndpoints(audience + "/finance/")

	gate, err := identity.OpenGate(t.Context(), cfg, issuer.HTTPClient(), clock)

	require.ErrorContains(t, err, "empty or dot segment in public path prefix")
	require.Nil(t, gate)
}

func TestClockLeewayAcceptsAnAssertionThatJustExpired(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))
	expiring := func(ago time.Duration) string {
		return issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"exp": epoch.Add(-ago).Unix()}))
	}

	_, err := verify(gate, isisHeader, expiring(20*time.Second))
	require.NoError(t, err)

	_, err = verify(gate, isisHeader, expiring(40*time.Second))
	require.Error(t, err)
}

func TestAServiceAssertionIsAMachine(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))

	service, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"subject_type": "service"})))
	require.NoError(t, err)
	person, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"sub": "abc@clients"})))
	require.NoError(t, err)

	require.True(t, service.Machine)
	require.False(t, person.Machine, "isis states the subject type, so the subject's shape says nothing")
}

func TestAStandardClientSubjectIsAMachine(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileStandard, standardProxy(issuer))

	for name, extra := range map[string]map[string]any{
		"a subject that is its own client": {"client_id": "user-1"},
		"a client subject suffix":          {"sub": "abc@clients"},
	} {
		t.Run(name, func(t *testing.T) {
			verified, err := verify(gate, standardHeader, issuer.Sign("JWT", claimsOf(issuer, extra)))

			require.NoError(t, err)
			require.True(t, verified.Machine)
		})
	}
}

func TestAStandardGateReadsOnlyTheConfiguredAssertionHeader(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileStandard, standardProxy(issuer))
	assertion := issuer.Sign("JWT", claimsOf(issuer, nil))

	verified, err := verify(gate, isisHeader, assertion)

	require.ErrorIs(t, err, sdk.ErrNoCredential)
	require.Empty(t, verified)
}

func TestAStandardGateRejectsAnUntrustedPeerWithoutAnAssertion(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileStandard, standardProxy(issuer))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, graphQLPath, nil)
	request.RemoteAddr = "198.51.100.1:1234"

	verified, err := gate.Verify(request)

	require.ErrorIs(t, err, sdk.ErrUntrustedSource)
	require.Empty(t, verified)
}

func TestAnAuthentikOutpostShapedAssertionIsABrowserSession(t *testing.T) {
	issuer := newIssuer(t)
	settings := standardProxy(issuer)
	settings.Audience = "authentik-client-id"
	gate := openGate(t, issuer, config.ProfileStandard, settings)
	claims := claimsOf(issuer, map[string]any{
		"aud": "authentik-client-id", "nbf": nil, "subject_type": nil, "credential": nil, "exp": epoch.Add(8 * time.Hour).Unix(),
		"email_verified": false, "preferred_username": "ada", "sid": "s", "groups": []string{"nabu-admins"},
	})

	verified, err := verify(gate, standardHeader, issuer.Sign("JWT", claims))

	require.NoError(t, err)
	require.Empty(t, verified.Scopes)
	require.True(t, verified.BrowserSession)
	require.False(t, verified.EmailVerified)
	require.Equal(t, []string{"nabu-admins"}, verified.Groups)
}

func TestTheStandardProfileReadsNestedGroupsAndListedScopes(t *testing.T) {
	issuer := newIssuer(t)
	settings := standardProxy(issuer)
	settings.GroupsClaim = []string{"realm_access", "roles"}
	gate := openGate(t, issuer, config.ProfileStandard, settings)
	cases := map[string]struct {
		scp  any
		want []string
	}{
		"a list":                   {scp: []string{"nabu:read"}, want: []string{"nabu:read"}},
		"a space separated string": {scp: "nabu:read nabu:write", want: []string{"nabu:read", "nabu:write"}},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			claims := claimsOf(issuer, map[string]any{"realm_access": map[string]any{"roles": []string{"a", "b"}}, "scp": c.scp})

			verified, err := verify(gate, standardHeader, issuer.Sign("JWT", claims))

			require.NoError(t, err)
			require.Equal(t, []string{"a", "b"}, verified.Groups)
			require.Equal(t, c.want, verified.Scopes)
		})
	}
}

func TestAStandardGroupsClaimMayBeASingleNameAndANullOneIsNotStated(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileStandard, standardProxy(issuer))
	signed := func(groups any) store.ExternalIdentity {
		claims := claimsOf(issuer, nil)
		claims["groups"] = groups
		verified, err := verify(gate, standardHeader, issuer.Sign("JWT", claims))
		require.NoError(t, err)
		return verified
	}

	single := signed("nabu-admins")
	null := signed(nil)

	require.Equal(t, []string{"nabu-admins"}, single.Groups)
	require.True(t, single.GroupsStated)
	require.False(t, null.GroupsStated)
}

func TestAnAssertionFromAnIssuerEndingInASlashIsVerified(t *testing.T) {
	issuer := isistest.NewServer(t, isistest.WithClock(clock), isistest.WithIssuerPath("/application/o/nabu/"))
	gate := openGate(t, issuer, config.ProfileStandard, standardProxy(issuer))

	verified, err := verify(gate, standardHeader, issuer.Sign("JWT", claimsOf(issuer, nil)))

	require.NoError(t, err)
	require.Equal(t, issuer.URL(), verified.Issuer)
}

func TestTheStandardAssertionTypeIsComparedAsAMediaType(t *testing.T) {
	issuer := newIssuer(t)
	untyped := issuer.Sign("", claimsOf(issuer, nil))
	typed := issuer.Sign("application/AT+JWT", claimsOf(issuer, nil))
	settings := standardProxy(issuer)

	_, err := verify(openGate(t, issuer, config.ProfileStandard, settings), standardHeader, untyped)
	require.NoError(t, err)
	_, err = verify(openGate(t, issuer, config.ProfileStandard, settings), standardHeader, typed)
	require.Error(t, err)

	settings.TokenType = "at+jwt"
	gate := openGate(t, issuer, config.ProfileStandard, settings)
	_, err = verify(gate, standardHeader, typed)
	require.NoError(t, err)
	_, err = verify(gate, standardHeader, untyped)
	require.Error(t, err)
}

func TestEmailIsVerifiedOnlyWhenTheTokenSaysSo(t *testing.T) {
	issuer := newIssuer(t)
	gate := openGate(t, issuer, config.ProfileIsis, isisProxy(issuer))
	cases := map[string]struct {
		claim any
		want  bool
	}{"absent": {nil, false}, "false": {false, false}, "true": {true, true}, "true as text": {"true", true}}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			verified, err := verify(gate, isisHeader, issuer.Sign(isistest.TypeAssertion, assertionClaims(issuer, map[string]any{"email_verified": c.claim})))

			require.NoError(t, err)
			require.Equal(t, c.want, verified.EmailVerified)
		})
	}
}

func TestAnUndiscoverableIssuerFailsToStart(t *testing.T) {
	issuer := newIssuer(t)
	cases := map[string]string{
		"missing metadata":    issuer.URL() + "/tenant",
		"an unreachable host": "http://127.0.0.1:1",
	}

	for name, address := range cases {
		t.Run(name, func(t *testing.T) {
			settings := isisProxy(issuer)
			settings.Issuer = address

			_, err := identity.OpenGate(t.Context(), gateConfig(config.ProfileIsis, settings), issuer.HTTPClient(), clock)

			require.Error(t, err)
		})
	}
}

package tokenidentity_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/tokenidentity"
)

const (
	keyID    = "key-1"
	audience = "https://nabu.test"
)

var epoch = time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)

type idp struct {
	server   *httptest.Server
	key      *rsa.PrivateKey
	issuer   string
	metadata http.HandlerFunc
}

func newIdP(t *testing.T) *idp {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider := &idp{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		provider.metadata(w, r)
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": keyID,
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)
	provider.issuer = provider.server.URL + "/"
	provider.metadata = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": provider.issuer, "jwks_uri": provider.server.URL + "/jwks"})
	}
	return provider
}

func (p *idp) settings() tokenidentity.Settings {
	return tokenidentity.Settings{
		Issuer: p.issuer, Audience: audience,
		Claims: tokenidentity.ClaimNames{Email: "email", Name: "name", Groups: "groups", Scope: "scope"},
	}
}

func (p *idp) verifier(t *testing.T, settings tokenidentity.Settings) *tokenidentity.Verifier {
	t.Helper()
	verifier, err := tokenidentity.New(t.Context(), settings, p.server.Client(), func() time.Time { return epoch })
	require.NoError(t, err)
	return verifier
}

func (p *idp) claims(extra jwt.MapClaims) jwt.MapClaims {
	claims := jwt.MapClaims{
		"iss": p.issuer, "aud": []string{audience}, "sub": "user-1",
		"exp": epoch.Add(5 * time.Minute).Unix(), "nbf": epoch.Add(-time.Minute).Unix(),
		"email": "ada@example.test", "name": "Ada",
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

func (p *idp) sign(t *testing.T, claims jwt.MapClaims, headers map[string]any) string {
	t.Helper()
	return signWith(t, p.key, keyID, claims, headers)
}

func signWith(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims, headers map[string]any) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	for name, value := range headers {
		token.Header[name] = value
	}
	signed, err := token.SignedString(key)
	require.NoError(t, err)
	return signed
}

func TestAGoodAssertionBecomesAnExternalIdentity(t *testing.T) {
	provider := newIdP(t)
	verifier := provider.verifier(t, provider.settings())
	claims := provider.claims(jwt.MapClaims{"groups": []string{"staff", "nabu-admins"}, "scope": "nabu:read nabu:write", "email_verified": true})

	identity, err := verifier.Verify(t.Context(), provider.sign(t, claims, nil))

	require.NoError(t, err)
	require.Equal(t, provider.issuer, identity.Issuer)
	require.Equal(t, "user-1", identity.Subject)
	require.Equal(t, "ada@example.test", identity.Email)
	require.True(t, identity.EmailVerified)
	require.Equal(t, "Ada", identity.Name)
	require.Equal(t, []string{"staff", "nabu-admins"}, identity.Groups)
	require.Equal(t, []string{"nabu:read", "nabu:write"}, identity.Scopes)
	require.False(t, identity.Unscoped)
	require.False(t, identity.Machine)
	require.True(t, identity.ValidUntil.Equal(epoch.Add(5*time.Minute+30*time.Second)), "valid until %s", identity.ValidUntil)
}

func TestARejectedAssertionIsInvalid(t *testing.T) {
	provider := newIdP(t)
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	cases := map[string]string{
		"a wrong audience":         provider.sign(t, provider.claims(jwt.MapClaims{"aud": []string{"https://elsewhere.test"}}), nil),
		"a wrong issuer":           provider.sign(t, provider.claims(jwt.MapClaims{"iss": "https://other.test/"}), nil),
		"an expired assertion":     provider.sign(t, provider.claims(jwt.MapClaims{"exp": epoch.Add(-time.Minute).Unix()}), nil),
		"an assertion not yet due": provider.sign(t, provider.claims(jwt.MapClaims{"nbf": epoch.Add(time.Minute).Unix()}), nil),
		"no expiry":                provider.sign(t, provider.claims(jwt.MapClaims{"exp": nil}), nil),
		"no subject":               provider.sign(t, provider.claims(jwt.MapClaims{"sub": nil}), nil),
		"a bad signature":          signWith(t, other, keyID, provider.claims(nil), nil),
		"an unknown key id":        signWith(t, provider.key, "rotated-away", provider.claims(nil), nil),
		"not a token":              "garbage",
	}
	verifier := provider.verifier(t, provider.settings())

	for name, assertion := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := verifier.Verify(context.Background(), assertion)

			require.ErrorIs(t, err, tokenidentity.ErrInvalidToken)
		})
	}
}

func TestClockLeewayAcceptsAnAssertionThatJustExpired(t *testing.T) {
	provider := newIdP(t)
	verifier := provider.verifier(t, provider.settings())

	_, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(jwt.MapClaims{"exp": epoch.Add(-20 * time.Second).Unix()}), nil))
	require.NoError(t, err)

	_, err = verifier.Verify(t.Context(), provider.sign(t, provider.claims(jwt.MapClaims{"exp": epoch.Add(-40 * time.Second).Unix()}), nil))
	require.ErrorIs(t, err, tokenidentity.ErrInvalidToken)
}

func TestTheTokenTypeIsCheckedOnlyWhenConfigured(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	untyped := provider.sign(t, provider.claims(nil), map[string]any{"typ": "JWT"})
	typed := provider.sign(t, provider.claims(nil), map[string]any{"typ": "at+jwt"})

	_, err := provider.verifier(t, settings).Verify(t.Context(), untyped)
	require.NoError(t, err)

	settings.TokenType = "at+jwt"
	verifier := provider.verifier(t, settings)
	_, err = verifier.Verify(t.Context(), typed)
	require.NoError(t, err)
	_, err = verifier.Verify(t.Context(), untyped)
	require.ErrorIs(t, err, tokenidentity.ErrInvalidToken)
	_, err = verifier.Verify(t.Context(), provider.sign(t, provider.claims(nil), map[string]any{"typ": "application/AT+JWT"}))
	require.NoError(t, err, "a media type may be written with its application/ prefix in any case")
}

func TestCustomClaimNamesAndListShapesAreRead(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	settings.Claims = tokenidentity.ClaimNames{Email: "mail", Name: "display", Groups: "roles", Scope: "scp"}
	verifier := provider.verifier(t, settings)
	cases := map[string]struct {
		roles any
		scp   any
		want  []string
		scope []string
	}{
		"arrays":                 {roles: []string{"a", "b"}, scp: []string{"nabu:read"}, want: []string{"a", "b"}, scope: []string{"nabu:read"}},
		"space separated string": {roles: "a b", scp: "nabu:read nabu:write", want: []string{"a", "b"}, scope: []string{"nabu:read", "nabu:write"}},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			claims := provider.claims(jwt.MapClaims{"email": nil, "name": nil, "mail": "grace@example.test", "display": "Grace", "roles": c.roles, "scp": c.scp})

			identity, err := verifier.Verify(t.Context(), provider.sign(t, claims, nil))

			require.NoError(t, err)
			require.Equal(t, "grace@example.test", identity.Email)
			require.Equal(t, "Grace", identity.Name)
			require.Equal(t, c.want, identity.Groups)
			require.Equal(t, c.scope, identity.Scopes)
			require.False(t, identity.Unscoped)
		})
	}
}

func TestAnAbsentScopeClaimGrantsNoScopes(t *testing.T) {
	provider := newIdP(t)
	verifier := provider.verifier(t, provider.settings())

	identity, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(nil), nil))

	require.NoError(t, err)
	require.Empty(t, identity.Scopes)
	require.False(t, identity.Unscoped)
}

func TestWithoutAConfiguredScopeClaimTheIdentityIsUnscoped(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	settings.Claims.Scope = ""
	verifier := provider.verifier(t, settings)

	identity, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(jwt.MapClaims{"scope": "nabu:write"}), nil))

	require.NoError(t, err)
	require.True(t, identity.Unscoped)
	require.Empty(t, identity.Scopes)
}

func TestEmailIsVerifiedOnlyWhenTheTokenSaysSo(t *testing.T) {
	provider := newIdP(t)
	verifier := provider.verifier(t, provider.settings())
	cases := map[string]struct {
		claim any
		want  bool
	}{"absent": {nil, false}, "false": {false, false}, "true": {true, true}}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			identity, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(jwt.MapClaims{"email_verified": c.claim}), nil))

			require.NoError(t, err)
			require.Equal(t, c.want, identity.EmailVerified)
		})
	}
}

func TestMachineAssertionsAreMarked(t *testing.T) {
	provider := newIdP(t)
	verifier := provider.verifier(t, provider.settings())
	cases := map[string]jwt.MapClaims{
		"a client credentials grant": {"gty": "client-credentials"},
		"a client subject":           {"sub": "abc@clients"},
		"a service subject type":     {"subject_type": "service"},
	}

	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			identity, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(extra), nil))

			require.NoError(t, err)
			require.True(t, identity.Machine)
		})
	}
}

func TestDiscoveryFallsBackToTheAuthorizationServerMetadata(t *testing.T) {
	provider := newIdP(t)
	provider.metadata = http.NotFound
	mux := http.NewServeMux()
	mux.Handle("/", provider.server.Config.Handler)
	mux.HandleFunc("/.well-known/oauth-authorization-server/", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": provider.issuer, "jwks_uri": provider.server.URL + "/jwks"})
	})
	provider.server.Config.Handler = mux

	verifier := provider.verifier(t, provider.settings())

	_, err := verifier.Verify(t.Context(), provider.sign(t, provider.claims(nil), nil))
	require.NoError(t, err)
}

func TestAnUndiscoverableIssuerFailsToStart(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	cases := map[string]func(){
		"missing metadata":    func() { provider.metadata = http.NotFound },
		"a different issuer":  func() { settings.Issuer = provider.issuer + "tenant/" },
		"an unreachable host": func() { settings.Issuer = "http://127.0.0.1:1/" },
	}

	for name, break_ := range cases {
		t.Run(name, func(t *testing.T) {
			break_()

			_, err := tokenidentity.New(t.Context(), settings, provider.server.Client(), func() time.Time { return epoch })

			require.Error(t, err)
		})
	}
}

func TestAnAssertionShapedLikeTheIsisGateIsAccepted(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	settings.TokenType = "isis-assertion+jwt"
	verifier := provider.verifier(t, settings)
	claims := provider.claims(jwt.MapClaims{
		"iat": epoch.Unix(), "jti": "once", "credential": "session", "client_id": "app", "subject_type": "user",
		"scope": "nabu:read nabu:write", "groups": []string{"family"}, "given_name": "Ada", "family_name": "Lovelace",
		"exp": epoch.Add(time.Minute).Unix(),
	})

	identity, err := verifier.Verify(t.Context(), provider.sign(t, claims, map[string]any{"typ": "isis-assertion+jwt"}))

	require.NoError(t, err)
	require.Equal(t, []string{"nabu:read", "nabu:write"}, identity.Scopes)
	require.Equal(t, []string{"family"}, identity.Groups)
	require.False(t, identity.Machine)
	require.False(t, identity.EmailVerified)
}

func TestAnAssertionShapedLikeAnAuthentikOutpostTokenIsAccepted(t *testing.T) {
	provider := newIdP(t)
	settings := provider.settings()
	settings.Audience = "authentik-client-id"
	verifier := provider.verifier(t, settings)
	claims := provider.claims(jwt.MapClaims{
		"aud": "authentik-client-id", "nbf": nil, "exp": epoch.Add(8 * time.Hour).Unix(),
		"email_verified": false, "preferred_username": "ada", "sid": "s", "groups": []string{"nabu-admins"},
	})
	token := provider.sign(t, claims, map[string]any{"typ": "JWT"})

	first, err := verifier.Verify(t.Context(), token)
	require.NoError(t, err)
	second, err := verifier.Verify(t.Context(), token)
	require.NoError(t, err)

	require.Empty(t, first.Scopes)
	require.False(t, first.EmailVerified)
	require.Equal(t, first, second)
}

func TestAnIssuerWithOrWithoutAPathIsDiscovered(t *testing.T) {
	for name, path := range map[string]string{"a bare origin": "", "an authentik provider path": "/application/o/nabu/"} {
		t.Run(name, func(t *testing.T) {
			var base string
			mux := http.NewServeMux()
			mux.HandleFunc(strings.TrimSuffix(path, "/")+"/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]string{"issuer": base + path, "jwks_uri": base + "/jwks"})
			})
			mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"keys":[]}`)) })
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			base = server.URL

			_, err := tokenidentity.New(t.Context(), tokenidentity.Settings{Issuer: base + path, Audience: "a"}, server.Client(), func() time.Time { return epoch })

			require.NoError(t, err)
		})
	}
}

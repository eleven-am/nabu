package tokenidentity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	leeway          = 30 * time.Second
	keyFetchTimeout = 10 * time.Second

	applicationMediaPrefix = "application/"
)

var (
	ErrInvalidToken = errors.New("invalid identity token")

	signingMethods = []string{"RS256", "ES256"}
)

type Settings struct {
	Issuer    string
	Audience  string
	TokenType string
	Claims    ClaimNames
}

type Verifier struct {
	settings Settings
	keys     keyfunc.Keyfunc
	parser   *jwt.Parser
}

func New(ctx context.Context, settings Settings, client *http.Client, now func() time.Time) (*Verifier, error) {
	jwksURI, err := discoverJWKSURI(ctx, client, settings.Issuer)
	if err != nil {
		return nil, err
	}
	failFirstFetch := false
	keys, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{jwksURI}, keyfunc.Override{
		Client:                    client,
		HTTPTimeout:               keyFetchTimeout,
		NoErrorReturnFirstHTTPReq: &failFirstFetch,
	})
	if err != nil {
		return nil, fmt.Errorf("load the signing keys of issuer %q: %w", settings.Issuer, err)
	}
	parser := jwt.NewParser(
		jwt.WithValidMethods(signingMethods),
		jwt.WithIssuer(settings.Issuer),
		jwt.WithAudience(settings.Audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(leeway),
		jwt.WithTimeFunc(now),
	)
	return &Verifier{settings: settings, keys: keys, parser: parser}, nil
}

func (v *Verifier) Verify(ctx context.Context, raw string) (store.ExternalIdentity, error) {
	claims := jwt.MapClaims{}
	token, err := v.parser.ParseWithClaims(raw, claims, v.keys.KeyfuncCtx(ctx))
	if err != nil {
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if err = v.requireTokenType(token); err != nil {
		return store.ExternalIdentity{}, err
	}
	return v.identityOf(claims)
}

func (v *Verifier) requireTokenType(token *jwt.Token) error {
	if v.settings.TokenType == "" {
		return nil
	}
	if typ, _ := token.Header["typ"].(string); mediaSubtype(typ) != mediaSubtype(v.settings.TokenType) {
		return fmt.Errorf("%w: token type is %q, not %q", ErrInvalidToken, typ, v.settings.TokenType)
	}
	return nil
}

func mediaSubtype(tokenType string) string {
	return strings.TrimPrefix(strings.ToLower(tokenType), applicationMediaPrefix)
}

func (v *Verifier) identityOf(claims jwt.MapClaims) (store.ExternalIdentity, error) {
	identity := v.settings.Claims.Identity(v.settings.Issuer, claims)
	if identity.Subject == "" {
		return store.ExternalIdentity{}, fmt.Errorf("%w: the assertion has no subject", ErrInvalidToken)
	}
	expiry, err := claims.GetExpirationTime()
	if err != nil || expiry == nil {
		return store.ExternalIdentity{}, fmt.Errorf("%w: the assertion has no expiry", ErrInvalidToken)
	}
	identity.ValidUntil = expiry.Add(leeway)
	return identity, nil
}

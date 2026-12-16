package proxyauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	leeway            = 30 * time.Second
	keyFetchTimeout   = 10 * time.Second
	machineGrantType  = "client-credentials"
	serviceSubject    = "service"
	machineSubjectEnd = "@clients"

	applicationMediaPrefix = "application/"
)

var (
	ErrInvalidAssertion = errors.New("invalid proxy assertion")

	signingMethods = []string{"RS256", "ES256"}
)

type Verifier struct {
	settings config.Proxy
	keys     keyfunc.Keyfunc
	parser   *jwt.Parser
}

func New(ctx context.Context, settings config.Proxy, client *http.Client, now func() time.Time) (*Verifier, error) {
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
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", ErrInvalidAssertion, err)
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
		return fmt.Errorf("%w: token type is %q, not %q", ErrInvalidAssertion, typ, v.settings.TokenType)
	}
	return nil
}

func mediaSubtype(tokenType string) string {
	return strings.TrimPrefix(strings.ToLower(tokenType), applicationMediaPrefix)
}

func (v *Verifier) identityOf(claims jwt.MapClaims) (store.ExternalIdentity, error) {
	subject, err := claims.GetSubject()
	if err != nil || subject == "" {
		return store.ExternalIdentity{}, fmt.Errorf("%w: the assertion has no subject", ErrInvalidAssertion)
	}
	expiry, err := claims.GetExpirationTime()
	if err != nil || expiry == nil {
		return store.ExternalIdentity{}, fmt.Errorf("%w: the assertion has no expiry", ErrInvalidAssertion)
	}
	scopes, scopesAsserted := ListClaim(claims[v.settings.ScopeClaim])
	return store.ExternalIdentity{
		Issuer:         v.settings.Issuer,
		Subject:        subject,
		Email:          TextClaim(claims[v.settings.EmailClaim]),
		EmailVerified:  emailVerified(claims),
		Name:           TextClaim(claims[v.settings.NameClaim]),
		Groups:         groupsOf(claims[v.settings.GroupsClaim]),
		Scopes:         scopes,
		ScopesAsserted: scopesAsserted,
		Machine:        isMachine(claims, subject),
		ValidUntil:     expiry.Add(leeway),
	}, nil
}

func emailVerified(claims jwt.MapClaims) bool {
	asserted, present := claims["email_verified"].(bool)
	return asserted || !present
}

func isMachine(claims jwt.MapClaims, subject string) bool {
	return TextClaim(claims["gty"]) == machineGrantType || TextClaim(claims["subject_type"]) == serviceSubject || strings.HasSuffix(subject, machineSubjectEnd)
}

func TextClaim(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func groupsOf(value any) []string {
	groups, _ := ListClaim(value)
	return groups
}

func ListClaim(value any) ([]string, bool) {
	switch typed := value.(type) {
	case string:
		return strings.Fields(typed), true
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := TextClaim(item); text != "" && !slices.Contains(items, text) {
				items = append(items, text)
			}
		}
		return items, true
	default:
		return nil, false
	}
}

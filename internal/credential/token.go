package credential

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	minJWTSecretBytes = 32
	tokenIssuer       = "nabu"
)

// ErrInvalidToken is wrapped by every error from TokenIssuer.Parse.
var ErrInvalidToken = errors.New("invalid token")

// TokenIssuer signs and verifies nabu's session tokens: HS256 JWTs carrying the user,
// the user's credential version, and an expiry.
type TokenIssuer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// Token is a signed session token and the instant it stops being valid.
type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Claims is what a verified token states: the user, the credential version it was issued
// under, when it expires, and, for sessions created by an external sign-in, when that
// sign-in happened (otherwise the zero time).
type Claims struct {
	UserID           string
	Version          int32
	ExpiresAt        time.Time
	ExternalSignInAt time.Time
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Version          *int32           `json:"ver"`
	ExternalSignInAt *jwt.NumericDate `json:"auth_time,omitempty"`
}

// NewTokenIssuer returns a TokenIssuer signing with secret, which must be at least 32
// bytes. Tokens live for ttl, which must be positive, and now supplies the clock,
// which is required.
func NewTokenIssuer(secret []byte, ttl time.Duration, now func() time.Time) (*TokenIssuer, error) {
	if len(secret) < minJWTSecretBytes {
		return nil, fmt.Errorf("token secret must be at least %d bytes", minJWTSecretBytes)
	}
	if ttl <= 0 {
		return nil, errors.New("token ttl must be positive")
	}
	if now == nil {
		return nil, errors.New("token clock is required")
	}
	return &TokenIssuer{secret: secret, ttl: ttl, now: now}, nil
}

// Issue signs a token for userID and credential version that expires after the
// issuer's ttl. It fails when userID is empty.
func (i *TokenIssuer) Issue(userID string, version int32) (Token, error) {
	issuedAt := i.now().Truncate(time.Second)
	return i.sign(userID, version, issuedAt, issuedAt.Add(i.ttl), nil)
}

// IssueExternalSession signs a token for a user who signed in through an external
// identity provider at signedInAt. The token expires after the issuer's ttl or maxAge
// after signedInAt, whichever is sooner, so renewing it cannot extend the session
// beyond maxAge. It fails when userID is empty.
func (i *TokenIssuer) IssueExternalSession(userID string, version int32, signedInAt time.Time, maxAge time.Duration) (Token, error) {
	issuedAt := i.now().Truncate(time.Second)
	signedInAt = signedInAt.Truncate(time.Second)
	expiresAt := minTime(issuedAt.Add(i.ttl), signedInAt.Add(maxAge))
	return i.sign(userID, version, issuedAt, expiresAt, jwt.NewNumericDate(signedInAt))
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (i *TokenIssuer) sign(userID string, version int32, issuedAt, expiresAt time.Time, signedInAt *jwt.NumericDate) (Token, error) {
	if userID == "" {
		return Token{}, errors.New("token subject is required")
	}
	claims := tokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    tokenIssuer,
			IssuedAt:  jwt.NewNumericDate(issuedAt),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
		Version:          &version,
		ExternalSignInAt: signedInAt,
	}
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.secret)
	if err != nil {
		return Token{}, fmt.Errorf("sign token: %w", err)
	}

	return Token{Value: value, ExpiresAt: expiresAt}, nil
}

// RenewalDue reports whether a token expiring at expiresAt has less than half of the
// issuer's ttl left.
func (i *TokenIssuer) RenewalDue(expiresAt time.Time) bool {
	return expiresAt.Sub(i.now()) < i.ttl/2
}

// Parse verifies the signature, issuer, issue time and expiry of raw and returns its
// claims. Every failure, including a missing subject or credential version, wraps
// ErrInvalidToken.
func (i *TokenIssuer) Parse(raw string) (Claims, error) {
	var parsed tokenClaims
	_, err := jwt.ParseWithClaims(raw, &parsed, i.keyFunc,
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(i.now),
	)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if parsed.Subject == "" {
		return Claims{}, fmt.Errorf("%w: missing subject", ErrInvalidToken)
	}
	if parsed.Version == nil {
		return Claims{}, fmt.Errorf("%w: missing credential version", ErrInvalidToken)
	}

	claims := Claims{UserID: parsed.Subject, Version: *parsed.Version, ExpiresAt: parsed.ExpiresAt.Time}
	if parsed.ExternalSignInAt != nil {
		claims.ExternalSignInAt = parsed.ExternalSignInAt.Time
	}
	return claims, nil
}

func (i *TokenIssuer) keyFunc(*jwt.Token) (any, error) {
	return i.secret, nil
}

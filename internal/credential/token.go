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

var ErrInvalidToken = errors.New("invalid token")

type TokenIssuer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

type Token struct {
	Value     string
	ExpiresAt time.Time
}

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

func (i *TokenIssuer) Issue(userID string, version int32) (Token, error) {
	issuedAt := i.now().Truncate(time.Second)
	return i.sign(userID, version, issuedAt, issuedAt.Add(i.ttl), nil)
}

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

func (i *TokenIssuer) RenewalDue(expiresAt time.Time) bool {
	return expiresAt.Sub(i.now()) < i.ttl/2
}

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

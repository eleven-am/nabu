package enablebanking

import (
	"crypto/rsa"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	jwtIssuer   = "enablebanking.com"
	jwtAudience = "api.enablebanking.com"
	jwtLifetime = 10 * time.Minute
)

type tokenSigner struct {
	key   *rsa.PrivateKey
	appID string
}

func (s tokenSigner) sign(now time.Time) (string, error) {
	claims := jwt.MapClaims{
		"iss": jwtIssuer,
		"aud": jwtAudience,
		"iat": now.Unix(),
		"exp": now.Add(jwtLifetime).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = s.appID
	return token.SignedString(s.key)
}

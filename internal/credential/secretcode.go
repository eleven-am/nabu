package credential

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	secretCodeBytes  = 32
	secretCodePrefix = 8
	apiKeyMarker     = "nbu_"
	oauthMarker      = "nbo_"
)

type APIKey struct {
	Raw    string
	Hash   string
	Prefix string
}

func NewAPIKey() (APIKey, error) {
	raw, err := newSecretCode(apiKeyMarker)
	if err != nil {
		return APIKey{}, fmt.Errorf("generate api key: %w", err)
	}
	return APIKey{Raw: raw, Hash: hashSecretCode(raw), Prefix: raw[:secretCodePrefix]}, nil
}

func HashAPIKey(raw string) string {
	return hashSecretCode(raw)
}

func IsAPIKey(raw string) bool {
	return strings.HasPrefix(raw, apiKeyMarker)
}

type OAuthSecret struct {
	Raw  string
	Hash string
}

func NewOAuthSecret() (OAuthSecret, error) {
	raw, err := newSecretCode(oauthMarker)
	if err != nil {
		return OAuthSecret{}, fmt.Errorf("generate oauth secret: %w", err)
	}
	return OAuthSecret{Raw: raw, Hash: hashSecretCode(raw)}, nil
}

func HashOAuthSecret(raw string) string {
	return hashSecretCode(raw)
}

func IsOAuthSecret(raw string) bool {
	return strings.HasPrefix(raw, oauthMarker)
}

func newSecretCode(marker string) (string, error) {
	random := make([]byte, secretCodeBytes)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return marker + base64.RawURLEncoding.EncodeToString(random), nil
}

func hashSecretCode(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

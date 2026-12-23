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

// APIKey is a long-lived key a person gives to a program to act on their behalf. Raw is
// the key as issued, Hash is the form to store, and Prefix is its first characters,
// safe to show so a person can recognise the key.
type APIKey struct {
	Raw    string
	Hash   string
	Prefix string
}

// NewAPIKey generates a random key beginning with "nbu_". It fails only when the
// system's random source fails.
func NewAPIKey() (APIKey, error) {
	raw, err := newSecretCode(apiKeyMarker)
	if err != nil {
		return APIKey{}, fmt.Errorf("generate api key: %w", err)
	}
	return APIKey{Raw: raw, Hash: hashSecretCode(raw), Prefix: raw[:secretCodePrefix]}, nil
}

// HashAPIKey returns the stored form of the presented API key raw.
func HashAPIKey(raw string) string {
	return hashSecretCode(raw)
}

// IsAPIKey reports whether raw has the shape of an API key. It does not check validity.
func IsAPIKey(raw string) bool {
	return strings.HasPrefix(raw, apiKeyMarker)
}

// OAuthSecret is a random secret issued during the OAuth flow, such as a client secret.
// Raw is the secret as issued and Hash is the form to store.
type OAuthSecret struct {
	Raw  string
	Hash string
}

// NewOAuthSecret generates a random secret beginning with "nbo_". It fails only when
// the system's random source fails.
func NewOAuthSecret() (OAuthSecret, error) {
	raw, err := newSecretCode(oauthMarker)
	if err != nil {
		return OAuthSecret{}, fmt.Errorf("generate oauth secret: %w", err)
	}
	return OAuthSecret{Raw: raw, Hash: hashSecretCode(raw)}, nil
}

// HashOAuthSecret returns the stored form of the presented OAuth secret raw.
func HashOAuthSecret(raw string) string {
	return hashSecretCode(raw)
}

// IsOAuthSecret reports whether raw has the shape of an OAuth secret. It does not check validity.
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

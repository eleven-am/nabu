package secrets

import (
	"crypto/hkdf"
	"crypto/sha256"
	"fmt"
)

const (
	sessionSigningPurpose   = "nabu/session-jwt/v1"
	pageContinuationPurpose = "nabu/page-continuation/v1"
	derivedKeyBytes         = 32
)

func SessionSigningKey(secretKey []byte) ([]byte, error) {
	return derivedKey(secretKey, sessionSigningPurpose)
}

func PageContinuationKey(secretKey []byte) ([derivedKeyBytes]byte, error) {
	key, err := derivedKey(secretKey, pageContinuationPurpose)
	if err != nil {
		return [derivedKeyBytes]byte{}, err
	}
	return [derivedKeyBytes]byte(key), nil
}

func derivedKey(secretKey []byte, purpose string) ([]byte, error) {
	if len(secretKey) != keyBytes {
		return nil, fmt.Errorf("secret key must be %d bytes, got %d", keyBytes, len(secretKey))
	}
	return hkdf.Key(sha256.New, secretKey, nil, purpose, derivedKeyBytes)
}

package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

const (
	keyBytes       = 32
	formatVersion  = byte(0x01)
	versionBytes   = 1
	gcmNonceBytes  = 12
	sealedOverhead = versionBytes + gcmNonceBytes
)

// Errors returned by Sealer.Open. ErrUnsupportedVersion marks a value sealed in an
// unknown format version; ErrOpenFailed marks a value that is truncated, tampered with,
// sealed for another owner, or sealed under another key.
var (
	ErrUnsupportedVersion = errors.New("unsupported sealed version")
	ErrOpenFailed         = errors.New("sealed value could not be opened")
)

// Sealer encrypts and decrypts secret values with AES-256-GCM under one secret key, and
// derives purpose-specific keys from it. It is safe for concurrent use.
type Sealer struct {
	aead cipher.AEAD
	key  []byte
}

// NewSealer returns a Sealer for key, which must be exactly 32 bytes. The key is
// copied.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != keyBytes {
		return nil, fmt.Errorf("secret key must be %d bytes, got %d", keyBytes, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithNonceSize(block, gcmNonceBytes)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Sealer{aead: aead, key: append([]byte(nil), key...)}, nil
}

// DeriveKey returns a 32-byte key bound to purpose, computed as an HMAC-SHA256 of
// purpose under the Sealer's key. The same purpose always yields the same key.
func (s *Sealer) DeriveKey(purpose string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

// Seal encrypts plaintext and returns the sealed value: a format version byte, a fresh
// random nonce, and the authenticated ciphertext. owner is authenticated but not
// stored; the value can only be opened with the same owner.
func (s *Sealer) Seal(plaintext, owner []byte) ([]byte, error) {
	nonce := make([]byte, gcmNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	sealed := make([]byte, 0, sealedOverhead+len(plaintext)+s.aead.Overhead())
	sealed = append(sealed, formatVersion)
	sealed = append(sealed, nonce...)
	return s.aead.Seal(sealed, nonce, plaintext, owner), nil
}

// Open decrypts a value produced by Seal with the same owner and returns the
// plaintext. It wraps ErrUnsupportedVersion when the format version is unknown and
// ErrOpenFailed when the value is too short or fails authentication.
func (s *Sealer) Open(sealed, owner []byte) ([]byte, error) {
	if len(sealed) < sealedOverhead+s.aead.Overhead() {
		return nil, fmt.Errorf("%w: too short", ErrOpenFailed)
	}
	if sealed[0] != formatVersion {
		return nil, fmt.Errorf("%w: %#x", ErrUnsupportedVersion, sealed[0])
	}

	nonce := sealed[versionBytes:sealedOverhead]
	plaintext, err := s.aead.Open(nil, nonce, sealed[sealedOverhead:], owner)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOpenFailed, err)
	}
	return plaintext, nil
}

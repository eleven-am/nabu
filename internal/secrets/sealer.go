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

var (
	ErrUnsupportedVersion = errors.New("unsupported sealed version")
	ErrOpenFailed         = errors.New("sealed value could not be opened")
)

type Sealer struct {
	aead cipher.AEAD
	key  []byte
}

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

func (s *Sealer) DeriveKey(purpose string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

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

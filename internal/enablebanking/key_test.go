package enablebanking_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

func encodePEM(blockType string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
}

func TestParsePrivateKey_PKCS1(t *testing.T) {
	key := generateKey(t)

	parsed, err := enablebanking.ParsePrivateKey(encodePEM("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)))

	require.NoError(t, err)
	assert.True(t, key.Equal(parsed))
}

func TestParsePrivateKey_PKCS8(t *testing.T) {
	key := generateKey(t)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	parsed, err := enablebanking.ParsePrivateKey(encodePEM("PRIVATE KEY", der))

	require.NoError(t, err)
	assert.True(t, key.Equal(parsed))
}

func TestParsePrivateKey_RejectsNonRSA(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(ecKey)
	require.NoError(t, err)

	parsed, err := enablebanking.ParsePrivateKey(encodePEM("PRIVATE KEY", der))

	require.Error(t, err)
	assert.Nil(t, parsed)
	assert.Contains(t, err.Error(), "want RSA")
}

func TestParsePrivateKey_RejectsInvalidInput(t *testing.T) {
	tests := map[string][]byte{
		"empty":         nil,
		"not PEM":       []byte("not-a-pem"),
		"garbage block": encodePEM("PRIVATE KEY", []byte("garbage")),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			parsed, err := enablebanking.ParsePrivateKey(input)

			require.Error(t, err)
			assert.Nil(t, parsed)
		})
	}
}

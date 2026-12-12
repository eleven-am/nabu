package enablebanking_test

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

const testAppID = "test-app"

func generateKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return key
}

func newFakeClient(t *testing.T) (*enablebanking.Client, *ebfake.Server) {
	t.Helper()
	key := generateKey(t)
	fake := ebfake.New(t, testAppID, &key.PublicKey)
	client, err := enablebanking.NewClient(fake.Config(), testAppID, key)
	require.NoError(t, err)
	return client, fake
}

func newClientFor(t *testing.T, baseURL string) *enablebanking.Client {
	t.Helper()
	client, err := enablebanking.NewClient(enablebanking.Config{BaseURL: baseURL}, testAppID, generateKey(t))
	require.NoError(t, err)
	return client
}

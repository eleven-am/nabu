package ebfake_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

const appID = "fake-app"

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return key
}

func newClient(t *testing.T, fake *ebfake.Server, keyID string, key *rsa.PrivateKey) *enablebanking.Client {
	t.Helper()
	client, err := enablebanking.NewClient(fake.Config(), keyID, key)
	require.NoError(t, err)
	return client
}

func statusOf(t *testing.T, err error) int {
	t.Helper()
	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	return apiErr.Status
}

func TestRejectsJWTSignedWithUnregisteredKey(t *testing.T) {
	fake := ebfake.New(t, appID, &newKey(t).PublicKey)
	client := newClient(t, fake, appID, newKey(t))

	_, err := client.ListASPSPs(context.Background(), "FR")

	assert.Equal(t, http.StatusUnauthorized, statusOf(t, err))
	assert.Zero(t, fake.Calls(ebfake.ListASPSPs))
}

func TestRejectsJWTWithUnknownKeyID(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	client := newClient(t, fake, "other-app", key)

	_, err := client.ListASPSPs(context.Background(), "FR")

	assert.Equal(t, http.StatusUnauthorized, statusOf(t, err))
}

func TestRejectsMissingBearerToken(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)

	resp, err := http.Get(fake.Config().BaseURL + "/aspsps?country=FR")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestAcceptsJWTSignedWithRegisteredKey(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	client := newClient(t, fake, appID, key)

	_, err := client.ListASPSPs(context.Background(), "FR")

	require.NoError(t, err)
	assert.Equal(t, 1, fake.Calls(ebfake.ListASPSPs))
}

func TestCountsEachEndpointSeparately(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	fake.SetBalances("acc1")
	client := newClient(t, fake, appID, key)

	_, err := client.GetBalances(context.Background(), "acc1")
	require.NoError(t, err)
	_, err = client.GetBalances(context.Background(), "acc1")
	require.NoError(t, err)

	assert.Equal(t, 2, fake.Calls(ebfake.GetBalances))
	assert.Zero(t, fake.Calls(ebfake.GetTransactions))
}

func TestFaultAppliesToConfiguredCallsThenClears(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	fake.SetBalances("acc1")
	fake.Fail("/accounts/acc1/balances", ebfake.Fault{Status: http.StatusTooManyRequests, RetryAfter: 30 * time.Second, Times: 2})
	client := newClient(t, fake, appID, key)

	for range 2 {
		_, err := client.GetBalances(context.Background(), "acc1")
		var apiErr *enablebanking.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.True(t, apiErr.RateLimited())
		assert.Equal(t, 30*time.Second, apiErr.RetryAfter)
	}
	_, err := client.GetBalances(context.Background(), "acc1")

	require.NoError(t, err)
	assert.Equal(t, 3, fake.Calls(ebfake.GetBalances))
}

func TestFaultIsScopedToItsPath(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	fake.SetBalances("acc1")
	fake.SetBalances("acc2")
	fake.Fail("/accounts/acc1/balances", ebfake.Fault{Status: http.StatusInternalServerError})
	client := newClient(t, fake, appID, key)

	_, failing := client.GetBalances(context.Background(), "acc1")
	_, healthy := client.GetBalances(context.Background(), "acc2")

	assert.Equal(t, http.StatusInternalServerError, statusOf(t, failing))
	require.NoError(t, healthy)
}

func TestClearFaultRestoresNormalService(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	fake.SetBalances("acc1")
	fake.Fail("/accounts/acc1/balances", ebfake.Fault{Status: http.StatusInternalServerError})
	fake.ClearFault("/accounts/acc1/balances")
	client := newClient(t, fake, appID, key)

	_, err := client.GetBalances(context.Background(), "acc1")

	require.NoError(t, err)
}

func TestUnknownResourcesAreNotFound(t *testing.T) {
	key := newKey(t)
	fake := ebfake.New(t, appID, &key.PublicKey)
	client := newClient(t, fake, appID, key)

	_, balancesErr := client.GetBalances(context.Background(), "missing")
	_, transactionsErr := client.GetTransactions(context.Background(), "missing", "2026-01-01")
	_, accountsErr := client.GetAccounts(context.Background(), "missing")

	assert.Equal(t, http.StatusNotFound, statusOf(t, balancesErr))
	assert.Equal(t, http.StatusNotFound, statusOf(t, transactionsErr))
	assert.Equal(t, http.StatusNotFound, statusOf(t, accountsErr))
}

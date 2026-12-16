package oidc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/oidc"
	"github.com/eleven-am/nabu/internal/secrets"
)

func sealerOf(t *testing.T, fill byte) *secrets.Sealer {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = fill
	}
	sealer, err := secrets.NewSealer(key)
	require.NoError(t, err)
	return sealer
}

func TestASealedFlowOpensOnlyForTheSameKeyBeforeItExpires(t *testing.T) {
	now := time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)
	flow := oidc.Flow{State: "s", Nonce: "n", Verifier: "v", Expires: now.Add(time.Minute)}
	sealed, err := flow.Seal(sealerOf(t, 1))
	require.NoError(t, err)

	opened, err := oidc.OpenFlow(sealerOf(t, 1), sealed, now)
	require.NoError(t, err)
	require.Equal(t, flow.State, opened.State)
	require.Equal(t, flow.Verifier, opened.Verifier)

	_, err = oidc.OpenFlow(sealerOf(t, 2), sealed, now)
	require.ErrorIs(t, err, oidc.ErrFlowInvalid)
	_, err = oidc.OpenFlow(sealerOf(t, 1), sealed, now.Add(2*time.Minute))
	require.ErrorIs(t, err, oidc.ErrFlowInvalid)
	_, err = oidc.OpenFlow(sealerOf(t, 1), "not base64!", now)
	require.ErrorIs(t, err, oidc.ErrFlowInvalid)
}

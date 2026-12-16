//go:build live

package tokenidentity_test

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/tokenidentity"
)

func TestTheVerifierLoadsTheKeysOfALiveIssuer(t *testing.T) {
	issuer := os.Getenv("NABU_LIVE_ISSUER")
	require.NotEmpty(t, issuer, "set NABU_LIVE_ISSUER to the issuer URL to check")

	_, err := tokenidentity.New(t.Context(), tokenidentity.Settings{Issuer: issuer, Audience: "live-check"}, &http.Client{Timeout: 15 * time.Second}, time.Now)

	require.NoError(t, err)
}

//go:build live

package oidc_test

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/oidc"
)

func TestTheClientDiscoversALiveIssuer(t *testing.T) {
	issuer := os.Getenv("NABU_LIVE_OIDC_ISSUER")
	require.NotEmpty(t, issuer, "set NABU_LIVE_OIDC_ISSUER to the issuer URL to check")

	client, err := oidc.New(t.Context(), config.OIDC{Issuer: issuer, ClientID: "live-check", Scopes: []string{"openid"}, RedirectURL: "https://nabu.invalid/v1/auth/oidc/callback"}, &http.Client{Timeout: 15 * time.Second}, time.Now)
	require.NoError(t, err)

	location, _, err := client.Begin()
	require.NoError(t, err)
	require.Contains(t, location, "code_challenge_method=S256")
}

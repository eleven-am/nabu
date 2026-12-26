//go:build live

package identity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/secrets"
)

const liveTimeout = 15 * time.Second

func TestTheGateDiscoversALiveIssuer(t *testing.T) {
	issuer := os.Getenv("NABU_LIVE_ISSUER")
	require.NotEmpty(t, issuer, "set NABU_LIVE_ISSUER to the issuer URL to check")
	settings := config.Proxy{Issuer: issuer, Audience: "https://nabu.invalid", AssertionHeader: config.IsisAssertionHeader}

	_, err := identity.OpenGate(t.Context(), gateConfig(config.ProfileIsis, settings), &http.Client{Timeout: liveTimeout}, time.Now)

	require.NoError(t, err)
}

func TestTheRelyingPartyStartsASignInAtALiveIssuer(t *testing.T) {
	issuer := os.Getenv("NABU_LIVE_OIDC_ISSUER")
	require.NotEmpty(t, issuer, "set NABU_LIVE_OIDC_ISSUER to the issuer URL to check")
	sealer, err := secrets.NewSealer(make([]byte, 32))
	require.NoError(t, err)
	settings := config.OIDC{Issuer: issuer, ClientID: "live-check", ClientSecret: "live-check", Scopes: []string{"openid"}, GroupsClaim: []string{"groups"}, RedirectURL: "https://nabu.invalid/v1/auth/oidc/callback"}
	party, err := identity.OpenRelyingParty(t.Context(), config.ProfileIsis, settings, "https://nabu.invalid/mcp", sealer, &http.Client{Timeout: liveTimeout}, time.Now)
	require.NoError(t, err)

	start := httptest.NewRecorder()
	require.NoError(t, party.SignIn(start, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/start", nil)))

	require.Contains(t, start.Header().Get("Location"), "code_challenge_method=S256")
}

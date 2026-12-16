package oauth_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/store"
)

func newVerifier(f *fixture) auth.TokenVerifier {
	return oauth.NewVerifier(f.env.System, f.env.Deps, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func wallClockVerifier(verifier auth.TokenVerifier) auth.TokenVerifier {
	return func(ctx context.Context, raw string, request *http.Request) (*auth.TokenInfo, error) {
		info, err := verifier(ctx, raw, request)
		if info != nil {
			info.Expiration = time.Now().Add(time.Hour)
		}
		return info, err
	}
}

func TestVerifierDescribesAnOAuthTokenForTheMCPHandler(t *testing.T) {
	f := newFixture(t)
	tokens := f.issuedTokens(f.registerClient())

	info, err := newVerifier(f)(t.Context(), tokens.AccessToken, nil)

	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	principal, ok := httpapi.PrincipalOfToken(info)
	if !ok || principal.UserID != f.user.ID || principal.Scope != store.ScopeReadWrite || !principal.Authenticated {
		t.Fatalf("principal = %+v (ok=%v), want alice with read_write", principal, ok)
	}
	if len(info.Scopes) != 1 || info.Scopes[0] != "read_write" || info.UserID != f.user.ID.String() || !info.Expiration.Equal(f.env.Clock.Now().Add(time.Hour)) {
		t.Fatalf("token info = %+v", info)
	}
}

func TestVerifierAcceptsAnAPIKey(t *testing.T) {
	f := newFixture(t)
	created, err := store.Mutate(t.Context(), f.env.Caller(t, f.user, store.ScopeReadWrite), store.CreateApiKey, store.CreateApiKeyArgs{Name: "cli", Scope: golem.InputValueOf(store.ScopeRead)})
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}

	info, err := newVerifier(f)(t.Context(), created.Key, nil)

	principal, _ := httpapi.PrincipalOfToken(info)
	if err != nil || principal.Scope != store.ScopeRead || principal.UserID != f.user.ID {
		t.Fatalf("principal = %+v err=%v, want alice with read", principal, err)
	}
}

func TestVerifierRefusesLoginTokensAndUnknownTokens(t *testing.T) {
	f := newFixture(t)
	login, err := store.Mutate(t.Context(), f.env.Anonymous(t), store.Login, store.LoginArgs{Username: f.user.Username, Password: "correct horse battery"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	cases := map[string]string{
		"jwt login token": login.Token,
		"unknown nbo":     "nbo_unknown",
		"garbage":         "garbage",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := newVerifier(f)(t.Context(), raw, nil); !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("error = %v, want auth.ErrInvalidToken", err)
			}
		})
	}
}

func TestVerifierHidesInternalFailuresFromTheClient(t *testing.T) {
	f := newFixture(t)
	tokens := f.issuedTokens(f.registerClient())
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := newVerifier(f)(cancelled, tokens.AccessToken, nil)

	if err == nil || errors.Is(err, auth.ErrInvalidToken) || strings.Contains(err.Error(), "canceled") {
		t.Fatalf("error = %v, want an opaque non-token error", err)
	}
}

func TestMCPResourceRejectsRevokedGrantsWithAChallengePointingAtTheMetadata(t *testing.T) {
	f := newFixture(t)
	tokens := f.issuedTokens(f.registerClient())
	metadataURL := f.url("/.well-known/oauth-protected-resource/mcp")
	onWallClock := wallClockVerifier(newVerifier(f))
	protected := auth.RequireBearerToken(onWallClock, &auth.RequireBearerTokenOptions{ResourceMetadataURL: metadataURL})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	call := func(token string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		protected.ServeHTTP(recorder, request)
		return recorder
	}

	if call(tokens.AccessToken).Code != http.StatusNoContent {
		t.Fatal("a live token was refused")
	}
	if challenge := call("").Header().Get("Www-Authenticate"); !strings.Contains(challenge, metadataURL) {
		t.Fatalf("challenge for a missing token = %q, want the resource metadata url", challenge)
	}
	grant, found, err := f.env.System.OAuthGrants.FindFirst(t.Context(), store.OAuthGrants.Where(golem.All[store.OAuthGrant]()), store.OAuthGrants.Select(store.OAuthGrants.ID))
	if err != nil || !found {
		t.Fatalf("find grant: found=%v err=%v", found, err)
	}
	grantID, _ := golem.Value(grant, store.OAuthGrants.ID).Get()
	if _, err := store.Mutate(t.Context(), f.env.Caller(t, f.user, store.ScopeReadWrite), store.RevokeOAuthGrant, store.RevokeOAuthGrantArgs{ID: grantID}); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}
	revoked := call(tokens.AccessToken)
	if revoked.Code != http.StatusUnauthorized || !strings.Contains(revoked.Header().Get("Www-Authenticate"), "invalid_token") {
		t.Fatalf("revoked grant status=%d challenge=%q, want 401 invalid_token", revoked.Code, revoked.Header().Get("Www-Authenticate"))
	}
}

package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	oauthRedirect = "https://claude.ai/api/mcp/auth_callback"
	oauthVerifier = "0123456789012345678901234567890123456789012"
)

func oauthChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func oauthResource(env *storetest.Env) string {
	return env.Deps.Endpoints.MCPResource
}

func oauthClient(t *testing.T, env *storetest.Env) store.OAuthClientInfo {
	t.Helper()
	client, err := store.RegisterDynamicOAuthClient(context.Background(), env.System, env.Deps, store.DynamicOAuthClient{Name: "Claude", RedirectURIs: []string{oauthRedirect}})
	if err != nil {
		t.Fatalf("register client: %v", err)
	}
	return client
}

func oauthRequest(env *storetest.Env, client store.OAuthClientInfo, scope store.Scope) store.OAuthAuthorizationRequest {
	return store.OAuthAuthorizationRequest{
		ClientID:      client.ClientID,
		RedirectURI:   oauthRedirect,
		State:         "state-1",
		CodeChallenge: oauthChallenge(oauthVerifier),
		Resource:      oauthResource(env),
		Scope:         scope,
	}
}

func oauthApprovedCode(t *testing.T, env *storetest.Env, client store.OAuthClientInfo, user storetest.TestUser, requested, granted store.Scope) string {
	t.Helper()
	ctx := context.Background()
	handle, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, oauthRequest(env, client, requested))
	if err != nil {
		t.Fatalf("create authorization request: %v", err)
	}
	approved, err := store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, store.OAuthApproval{Handle: handle, UserID: user.ID, Scope: granted})
	if err != nil {
		t.Fatalf("approve authorization: %v", err)
	}
	return approved.Code
}

func oauthExchange(env *storetest.Env, client store.OAuthClientInfo, code string) (store.OAuthTokenSet, error) {
	return store.ExchangeOAuthCode(context.Background(), env.System, env.Deps, store.OAuthCodeExchange{
		Code:         code,
		ClientID:     client.ClientID,
		RedirectURI:  oauthRedirect,
		CodeVerifier: oauthVerifier,
		Resource:     oauthResource(env),
	})
}

func oauthIssued(t *testing.T, env *storetest.Env, client store.OAuthClientInfo, user storetest.TestUser, scope store.Scope) store.OAuthTokenSet {
	t.Helper()
	tokens, err := oauthExchange(env, client, oauthApprovedCode(t, env, client, user, scope, scope))
	if err != nil {
		t.Fatalf("exchange code: %v", err)
	}
	return tokens
}

func oauthAuthenticate(env *storetest.Env, raw string) (store.Principal, store.Credential, error) {
	return store.AuthenticateBearer(context.Background(), env.System, env.Deps, raw)
}

func oauthRefresh(env *storetest.Env, client store.OAuthClientInfo, refreshToken string, scope store.Scope) (store.OAuthTokenSet, error) {
	return store.RefreshOAuthToken(context.Background(), env.System, env.Deps, store.OAuthRefresh{
		RefreshToken: refreshToken,
		ClientID:     client.ClientID,
		Resource:     oauthResource(env),
		Scope:        scope,
	})
}

func requireRejected(t *testing.T, env *storetest.Env, raw, what string) {
	t.Helper()
	if _, _, err := oauthAuthenticate(env, raw); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("%s: authenticate error = %v, want ErrCredentialRejected", what, err)
	}
}

func TestOAuthCodeExchangeIssuesTokensThatAuthenticateTheGrantingUser(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)

	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	if !credential.IsOAuthSecret(tokens.AccessToken) || !credential.IsOAuthSecret(tokens.RefreshToken) {
		t.Fatalf("tokens are not oauth secrets")
	}
	if tokens.Scope != store.ScopeRead || tokens.ExpiresIn != time.Hour {
		t.Fatalf("token set scope=%s expires_in=%s, want read and 1h", tokens.Scope, tokens.ExpiresIn)
	}
	principal, credential, err := oauthAuthenticate(env, tokens.AccessToken)
	if err != nil {
		t.Fatalf("authenticate access token: %v", err)
	}
	if principal.UserID != alice.ID || principal.Scope != store.ScopeRead || !principal.Authenticated {
		t.Fatalf("principal = %+v, want authenticated alice with read scope", principal)
	}
	if credential.Kind != store.CredentialOAuth || !credential.ExpiresAt.Equal(env.Clock.Now().Add(time.Hour)) {
		t.Fatalf("credential = %+v, want oauth expiring in one hour", credential)
	}
	requireRejected(t, env, tokens.RefreshToken, "refresh token used as access token")
}

func TestOAuthPendingRequestHandleIsSingleUse(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	approval := store.OAuthApproval{Handle: handle, UserID: alice.ID, Scope: store.ScopeRead}

	if _, err := store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, approval); err != nil {
		t.Fatalf("first approval: %v", err)
	}
	if _, err := store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, approval); !errors.Is(err, store.ErrOAuthRequestNotFound) {
		t.Fatalf("second approval error = %v, want ErrOAuthRequestNotFound", err)
	}
	if _, err := store.FindOAuthAuthorizationRequest(ctx, env.System, env.Deps, handle); !errors.Is(err, store.ErrOAuthRequestNotFound) {
		t.Fatalf("find after approval error = %v, want ErrOAuthRequestNotFound", err)
	}
}

func TestOAuthConcurrentApprovalsOfOneRequestIssueOneCode(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	const attempts = 8
	results := make([]error, attempts)
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, results[i] = store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, store.OAuthApproval{Handle: handle, UserID: alice.ID, Scope: store.ScopeRead})
		}()
	}
	wg.Wait()

	succeeded := 0
	for _, result := range results {
		switch {
		case result == nil:
			succeeded++
		case !errors.Is(result, store.ErrOAuthRequestNotFound):
			t.Fatalf("unexpected approval error: %v", result)
		}
	}
	issued, err := env.System.OAuthCodes.Count(ctx, store.OAuthCodes.Where(store.OAuthCodes.Status.Eq(store.OAuthCodeIssued)))
	if err != nil {
		t.Fatalf("count issued codes: %v", err)
	}
	if succeeded != 1 || issued != 1 {
		t.Fatalf("approvals succeeded=%d issued codes=%d, want 1 and 1", succeeded, issued)
	}
}

func TestOAuthApprovalCannotWidenTheRequestedScope(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(context.Background(), env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	_, err = store.ApproveOAuthAuthorization(context.Background(), env.System, env.Deps, store.OAuthApproval{Handle: handle, UserID: alice.ID, Scope: store.ScopeReadWrite})
	if !errors.Is(err, store.ErrOAuthScopeExceeded) {
		t.Fatalf("approval error = %v, want ErrOAuthScopeExceeded", err)
	}
}

func TestOAuthApprovalMayLowerTheRequestedScope(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)

	tokens, err := oauthExchange(env, client, oauthApprovedCode(t, env, client, alice, store.ScopeReadWrite, store.ScopeRead))
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	principal, _, err := oauthAuthenticate(env, tokens.AccessToken)
	if err != nil || tokens.Scope != store.ScopeRead || principal.Scope != store.ScopeRead {
		t.Fatalf("scope=%s principal scope=%s err=%v, want read", tokens.Scope, principal.Scope, err)
	}
}

func TestOAuthRequestForAnotherResourceIsRefused(t *testing.T) {
	env := storetest.New(t)
	client := oauthClient(t, env)
	request := oauthRequest(env, client, store.ScopeRead)
	request.Resource = "https://elsewhere.test/mcp"

	_, err := store.CreateOAuthAuthorizationRequest(context.Background(), env.System, env.Deps, request)
	if !errors.Is(err, store.ErrOAuthInvalidTarget) {
		t.Fatalf("error = %v, want ErrOAuthInvalidTarget", err)
	}
}

func TestOAuthExpiredPendingRequestIsNotFound(t *testing.T) {
	env := storetest.New(t)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(context.Background(), env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	env.Clock.Advance(10*time.Minute + time.Second)

	if _, err := store.FindOAuthAuthorizationRequest(context.Background(), env.System, env.Deps, handle); !errors.Is(err, store.ErrOAuthRequestNotFound) {
		t.Fatalf("error = %v, want ErrOAuthRequestNotFound", err)
	}
}

func TestOAuthDeniedRequestCannotBeApproved(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	denied, err := store.DenyOAuthAuthorization(ctx, env.System, env.Deps, handle)
	if err != nil || denied.State != "state-1" || denied.RedirectURI != oauthRedirect {
		t.Fatalf("deny = %+v, %v, want the original redirect and state", denied, err)
	}
	_, err = store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, store.OAuthApproval{Handle: handle, UserID: alice.ID, Scope: store.ScopeRead})
	if !errors.Is(err, store.ErrOAuthRequestNotFound) {
		t.Fatalf("approve after deny error = %v, want ErrOAuthRequestNotFound", err)
	}
}

func TestOAuthSecretsAreLookedUpOnlyInTheirOwnStatus(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	handle, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, oauthRequest(env, client, store.ScopeRead))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	if _, err := oauthExchange(env, client, handle); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("pending handle exchanged as a code: error = %v, want ErrOAuthInvalidGrant", err)
	}
	approved, err := store.ApproveOAuthAuthorization(ctx, env.System, env.Deps, store.OAuthApproval{Handle: handle, UserID: alice.ID, Scope: store.ScopeRead})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}

	if _, err := store.FindOAuthAuthorizationRequest(ctx, env.System, env.Deps, approved.Code); !errors.Is(err, store.ErrOAuthRequestNotFound) {
		t.Fatalf("issued code found as a pending request: error = %v", err)
	}
}

func TestOAuthCodeExchangeRefusesMismatchedParameters(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	other := oauthClient(t, env)
	good := store.OAuthCodeExchange{ClientID: client.ClientID, RedirectURI: oauthRedirect, CodeVerifier: oauthVerifier, Resource: oauthResource(env)}
	cases := []struct {
		name   string
		mutate func(*store.OAuthCodeExchange)
		want   error
	}{
		{"another client", func(e *store.OAuthCodeExchange) { e.ClientID = other.ClientID }, store.ErrOAuthInvalidGrant},
		{"another redirect uri", func(e *store.OAuthCodeExchange) { e.RedirectURI = "https://evil.test/cb" }, store.ErrOAuthInvalidGrant},
		{"wrong pkce verifier", func(e *store.OAuthCodeExchange) { e.CodeVerifier = strings.Repeat("x", 43) }, store.ErrOAuthInvalidGrant},
		{"another resource", func(e *store.OAuthCodeExchange) { e.Resource = "https://elsewhere.test/mcp" }, store.ErrOAuthInvalidTarget},
		{"missing resource", func(e *store.OAuthCodeExchange) { e.Resource = "" }, store.ErrOAuthInvalidTarget},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := oauthApprovedCode(t, env, client, alice, store.ScopeRead, store.ScopeRead)
			exchange := good
			exchange.Code = code
			tc.mutate(&exchange)
			if _, err := store.ExchangeOAuthCode(context.Background(), env.System, env.Deps, exchange); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if _, err := oauthExchange(env, client, code); err != nil {
				t.Fatalf("refused attempt consumed the code: %v", err)
			}
		})
	}
}

func TestOAuthExpiredCodeIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	code := oauthApprovedCode(t, env, client, alice, store.ScopeRead, store.ScopeRead)

	env.Clock.Advance(time.Minute + time.Second)

	if _, err := oauthExchange(env, client, code); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("error = %v, want ErrOAuthInvalidGrant", err)
	}
}

func TestOAuthReplayedCodeRevokesTheTokensItIssued(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	code := oauthApprovedCode(t, env, client, alice, store.ScopeRead, store.ScopeRead)
	tokens, err := oauthExchange(env, client, code)
	if err != nil {
		t.Fatalf("first exchange: %v", err)
	}
	if _, _, err := oauthAuthenticate(env, tokens.AccessToken); err != nil {
		t.Fatalf("access token before replay: %v", err)
	}

	if _, err := oauthExchange(env, client, code); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("replay error = %v, want ErrOAuthInvalidGrant", err)
	}

	requireRejected(t, env, tokens.AccessToken, "access token after code replay")
	if _, err := oauthRefresh(env, client, tokens.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("refresh after code replay error = %v, want ErrOAuthInvalidGrant", err)
	}
}

func TestOAuthRefreshRotatesAndIssuesWorkingTokens(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	first := oauthIssued(t, env, client, alice, store.ScopeReadWrite)

	second, err := oauthRefresh(env, client, first.RefreshToken, "")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if second.AccessToken == first.AccessToken || second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh returned a token it had already issued")
	}
	principal, _, err := oauthAuthenticate(env, second.AccessToken)
	if err != nil || principal.UserID != alice.ID || principal.Scope != store.ScopeReadWrite {
		t.Fatalf("rotated access token principal=%+v err=%v", principal, err)
	}
	if _, err := oauthRefresh(env, client, second.RefreshToken, ""); err != nil {
		t.Fatalf("second rotation: %v", err)
	}
}

func TestOAuthReusedRefreshTokenRevokesTheWholeGrant(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	first := oauthIssued(t, env, client, alice, store.ScopeRead)
	second, err := oauthRefresh(env, client, first.RefreshToken, "")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if _, err := oauthRefresh(env, client, first.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("reuse error = %v, want ErrOAuthInvalidGrant", err)
	}

	requireRejected(t, env, second.AccessToken, "access token after refresh reuse")
	if _, err := oauthRefresh(env, client, second.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("refresh with the successor error = %v, want ErrOAuthInvalidGrant", err)
	}
}

func TestOAuthRefreshMayNarrowButNeverWidenScope(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	first := oauthIssued(t, env, client, alice, store.ScopeReadWrite)
	narrowed, err := oauthRefresh(env, client, first.RefreshToken, store.ScopeRead)
	if err != nil || narrowed.Scope != store.ScopeRead {
		t.Fatalf("narrowing: scope=%s err=%v, want read", narrowed.Scope, err)
	}

	if _, err := oauthRefresh(env, client, narrowed.RefreshToken, store.ScopeReadWrite); !errors.Is(err, store.ErrOAuthScopeExceeded) {
		t.Fatalf("widening error = %v, want ErrOAuthScopeExceeded", err)
	}
}

func requireScope(t *testing.T, env *storetest.Env, raw string, want store.Scope, what string) {
	t.Helper()
	principal, _, err := oauthAuthenticate(env, raw)
	if err != nil || principal.Scope != want {
		t.Fatalf("%s: scope=%s err=%v, want %s", what, principal.Scope, err, want)
	}
}

func TestOAuthReapprovingAClientWiderDoesNotWidenLiveTokens(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	narrow := oauthIssued(t, env, client, alice, store.ScopeRead)

	oauthIssued(t, env, client, alice, store.ScopeReadWrite)

	requireScope(t, env, narrow.AccessToken, store.ScopeRead, "access token issued as read")
	refreshed, err := oauthRefresh(env, client, narrow.RefreshToken, "")
	if err != nil || refreshed.Scope != store.ScopeRead {
		t.Fatalf("refresh: scope=%s err=%v, want read", refreshed.Scope, err)
	}
	requireScope(t, env, refreshed.AccessToken, store.ScopeRead, "refreshed access token")
}

func TestOAuthReapprovingAClientNarrowerRevokesTheWiderLiveTokens(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	wide := oauthIssued(t, env, client, alice, store.ScopeReadWrite)

	narrow := oauthIssued(t, env, client, alice, store.ScopeRead)

	if _, _, err := oauthAuthenticate(env, wide.AccessToken); !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("read_write access token after narrowing: err=%v, want it rejected", err)
	}
	if refreshed, err := oauthRefresh(env, client, wide.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("read_write refresh token after narrowing minted scope=%s err=%v, want invalid_grant", refreshed.Scope, err)
	}
	requireScope(t, env, narrow.AccessToken, store.ScopeRead, "the narrowed consent's access token")
}

func TestOAuthReapprovingAClientAtTheSameScopeKeepsTheLiveTokens(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	first := oauthIssued(t, env, client, alice, store.ScopeRead)

	oauthIssued(t, env, client, alice, store.ScopeRead)

	requireScope(t, env, first.AccessToken, store.ScopeRead, "the earlier install's access token")
}

func TestOAuthNarrowedRefreshKeepsTheOtherInstallsScope(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	first := oauthIssued(t, env, client, alice, store.ScopeReadWrite)
	second := oauthIssued(t, env, client, alice, store.ScopeReadWrite)

	narrowed, err := oauthRefresh(env, client, first.RefreshToken, store.ScopeRead)
	if err != nil {
		t.Fatalf("narrowing refresh: %v", err)
	}

	requireScope(t, env, narrowed.AccessToken, store.ScopeRead, "narrowed token")
	requireScope(t, env, second.AccessToken, store.ScopeReadWrite, "the other install's token")
}

func TestOAuthRefreshRefusesAnotherClientAndAnotherResource(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	other := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	if _, err := oauthRefresh(env, other, tokens.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("another client error = %v, want ErrOAuthInvalidGrant", err)
	}
	_, err := store.RefreshOAuthToken(context.Background(), env.System, env.Deps, store.OAuthRefresh{RefreshToken: tokens.RefreshToken, ClientID: client.ClientID, Resource: "https://elsewhere.test/mcp"})
	if !errors.Is(err, store.ErrOAuthInvalidTarget) {
		t.Fatalf("another resource error = %v, want ErrOAuthInvalidTarget", err)
	}
	if _, err := oauthRefresh(env, client, tokens.RefreshToken, ""); err != nil {
		t.Fatalf("refused attempts consumed the refresh token: %v", err)
	}
}

func TestOAuthExpiredRefreshTokenIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	env.Clock.Advance(30*24*time.Hour + time.Second)

	if _, err := oauthRefresh(env, client, tokens.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("error = %v, want ErrOAuthInvalidGrant", err)
	}
}

func TestOAuthExpiredAccessTokenIsRejected(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	env.Clock.Advance(time.Hour + time.Second)

	requireRejected(t, env, tokens.AccessToken, "expired access token")
}

func TestOAuthTokenForAnotherResourceIsRejected(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)
	moved := env.Deps
	moved.Endpoints = config.NewEndpoints("https://moved.test")

	_, _, err := store.AuthenticateBearer(context.Background(), env.System, moved, tokens.AccessToken)

	if !errors.Is(err, store.ErrCredentialRejected) {
		t.Fatalf("error = %v, want ErrCredentialRejected", err)
	}
}

func TestOAuthUnknownTokenIsRejected(t *testing.T) {
	env := storetest.New(t)

	requireRejected(t, env, "nbo_unknown", "unknown token")
}

func TestOAuthRevokingAnAccessTokenLeavesTheRefreshTokenUsable(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	if err := store.RevokeOAuthToken(context.Background(), env.System, env.Deps, tokens.AccessToken); err != nil {
		t.Fatalf("revoke access token: %v", err)
	}

	requireRejected(t, env, tokens.AccessToken, "revoked access token")
	if _, err := oauthRefresh(env, client, tokens.RefreshToken, ""); err != nil {
		t.Fatalf("refresh after access revocation: %v", err)
	}
}

func TestOAuthRevokingARefreshTokenRevokesTheGrant(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)

	if err := store.RevokeOAuthToken(context.Background(), env.System, env.Deps, tokens.RefreshToken); err != nil {
		t.Fatalf("revoke refresh token: %v", err)
	}

	requireRejected(t, env, tokens.AccessToken, "access token of a revoked grant")
	if _, err := oauthRefresh(env, client, tokens.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("refresh error = %v, want ErrOAuthInvalidGrant", err)
	}
}

func TestOAuthRevokingAnUnknownTokenSucceeds(t *testing.T) {
	env := storetest.New(t)

	if err := store.RevokeOAuthToken(context.Background(), env.System, env.Deps, "nbo_unknown"); err != nil {
		t.Fatalf("revoke unknown token: %v", err)
	}
}

func TestOAuthGrantsListOnlyTheCallersOwnAndRevokeDisconnectsThem(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	client := oauthClient(t, env)
	aliceTokens := oauthIssued(t, env, client, alice, store.ScopeRead)
	bobTokens := oauthIssued(t, env, client, bob, store.ScopeRead)
	aliceCaller := env.Caller(t, alice, store.ScopeReadWrite)

	grants, err := aliceCaller.OAuthGrants.FindMany(ctx, store.OAuthGrants.Where(golem.All[store.OAuthGrant]()), store.OAuthGrants.Select(store.OAuthGrants.ID, store.OAuthGrants.ClientName, store.OAuthGrants.RevokedAt))
	if err != nil || len(grants) != 1 {
		t.Fatalf("alice sees %d grants (err %v), want 1", len(grants), err)
	}
	grantID, _ := golem.Value(grants[0], store.OAuthGrants.ID).Get()
	if name, _ := golem.Value(grants[0], store.OAuthGrants.ClientName).Get(); name != "Claude" {
		t.Fatalf("grant client name = %q, want Claude", name)
	}

	if _, err := store.Mutate(ctx, aliceCaller, store.RevokeOAuthGrant, store.RevokeOAuthGrantArgs{ID: grantID}); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}

	requireRejected(t, env, aliceTokens.AccessToken, "access token of a revoked grant")
	if _, _, err := oauthAuthenticate(env, bobTokens.AccessToken); err != nil {
		t.Fatalf("bob's token was affected by alice's revocation: %v", err)
	}
	if _, err := oauthRefresh(env, client, aliceTokens.RefreshToken, ""); !errors.Is(err, store.ErrOAuthInvalidGrant) {
		t.Fatalf("refresh of a revoked grant error = %v, want ErrOAuthInvalidGrant", err)
	}
	if _, err := store.Mutate(ctx, aliceCaller, store.RevokeOAuthGrant, store.RevokeOAuthGrantArgs{ID: grantID}); err != nil {
		t.Fatalf("revoking twice must be idempotent: %v", err)
	}
}

func TestOAuthGrantRevocationRefusesAnotherUsersGrantAndReadScope(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	client := oauthClient(t, env)
	aliceTokens := oauthIssued(t, env, client, alice, store.ScopeRead)
	grant, found, err := env.System.OAuthGrants.FindFirst(ctx, store.OAuthGrants.Where(store.OAuthGrants.UserID.Eq(alice.ID)), store.OAuthGrants.Select(store.OAuthGrants.ID))
	if err != nil || !found {
		t.Fatalf("find grant: found=%v err=%v", found, err)
	}
	grantID, _ := golem.Value(grant, store.OAuthGrants.ID).Get()
	args := store.RevokeOAuthGrantArgs{ID: grantID}

	if _, err := store.Mutate(ctx, env.Caller(t, bob, store.ScopeReadWrite), store.RevokeOAuthGrant, args); err == nil {
		t.Fatal("bob revoked alice's grant")
	}
	if _, err := store.Mutate(ctx, env.Caller(t, alice, store.ScopeRead), store.RevokeOAuthGrant, args); err == nil {
		t.Fatal("a read-scoped caller revoked a grant")
	}
	if _, _, err := oauthAuthenticate(env, aliceTokens.AccessToken); err != nil {
		t.Fatalf("refused revocations still revoked the token: %v", err)
	}
}

func TestOAuthReauthorizingRestoresARevokedGrantWithoutRevivingOldTokens(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	old := oauthIssued(t, env, client, alice, store.ScopeRead)
	if err := store.RevokeOAuthToken(ctx, env.System, env.Deps, old.RefreshToken); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	fresh := oauthIssued(t, env, client, alice, store.ScopeRead)

	if _, _, err := oauthAuthenticate(env, fresh.AccessToken); err != nil {
		t.Fatalf("fresh token after reauthorization: %v", err)
	}
	requireRejected(t, env, old.AccessToken, "token issued before the revocation")
}

func TestOAuthUsingATokenRecordsGrantActivity(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)
	if _, _, err := oauthAuthenticate(env, tokens.AccessToken); err != nil {
		t.Fatalf("authenticate: %v", err)
	}

	grant, found, err := env.Caller(t, alice, store.ScopeRead).OAuthGrants.FindFirst(ctx, store.OAuthGrants.Where(golem.All[store.OAuthGrant]()), store.OAuthGrants.Select(store.OAuthGrants.LastUsedAt))
	if err != nil || !found {
		t.Fatalf("read grant: found=%v err=%v", found, err)
	}
	usedAt, used := golem.Value(grant, store.OAuthGrants.LastUsedAt).Get()
	if !used || !usedAt.Equal(env.Clock.Now().Truncate(time.Microsecond)) {
		t.Fatalf("last used = %v (set=%v), want the clock's now", usedAt, used)
	}
}

func TestOAuthRegistrationIsCappedAndDynamicClientsAreFindable(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	client := oauthClient(t, env)

	found, ok, err := store.FindOAuthClient(ctx, env.System, client.ClientID)
	if err != nil || !ok || found.Kind != store.OAuthClientDCR || found.Name != "Claude" || len(found.RedirectURIs) != 1 {
		t.Fatalf("find = %+v ok=%v err=%v, want the registered dcr client", found, ok, err)
	}
	if _, ok, err := store.FindOAuthClient(ctx, env.System, "dcr_unknown"); ok || err != nil {
		t.Fatalf("unknown client found=%v err=%v", ok, err)
	}
}

func TestOAuthMetadataClientCacheRefreshesInPlace(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	url := "https://client.test/oauth/client.json"
	expires := env.Clock.Now().Add(time.Hour)
	if _, err := store.CacheMetadataOAuthClient(ctx, env.System, env.Deps, store.MetadataOAuthClient{ClientID: url, Name: "First", RedirectURIs: []string{oauthRedirect}, ExpiresAt: expires}); err != nil {
		t.Fatalf("cache: %v", err)
	}

	updated, err := store.CacheMetadataOAuthClient(ctx, env.System, env.Deps, store.MetadataOAuthClient{ClientID: url, Name: "Second", RedirectURIs: []string{"https://client.test/cb"}, ExpiresAt: expires.Add(time.Hour)})

	if err != nil || updated.Name != "Second" || updated.RedirectURIs[0] != "https://client.test/cb" || updated.Kind != store.OAuthClientCIMD {
		t.Fatalf("updated = %+v err=%v, want the refreshed document", updated, err)
	}
	count, err := env.System.OAuthClients.Count(ctx, store.OAuthClients.Where(store.OAuthClients.ClientID.Eq(url)))
	if err != nil || count != 1 {
		t.Fatalf("rows for the client = %d err=%v, want 1", count, err)
	}
}

func TestOAuthPurgeRemovesStaleClientsAndKeepsLiveOnes(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	withGrant := oauthClient(t, env)
	oauthIssued(t, env, withGrant, alice, store.ScopeRead)
	idle := oauthClient(t, env)
	expiredURL := "https://stale.test/client.json"
	freshURL := "https://fresh.test/client.json"
	now := env.Clock.Now()
	for url, expires := range map[string]time.Time{expiredURL: now.Add(-time.Hour), freshURL: now.Add(time.Hour)} {
		if _, err := store.CacheMetadataOAuthClient(ctx, env.System, env.Deps, store.MetadataOAuthClient{ClientID: url, Name: "Doc", RedirectURIs: []string{oauthRedirect}, ExpiresAt: expires}); err != nil {
			t.Fatalf("cache %s: %v", url, err)
		}
	}
	env.Clock.Advance(10 * 365 * 24 * time.Hour)
	if _, err := store.CacheMetadataOAuthClient(ctx, env.System, env.Deps, store.MetadataOAuthClient{ClientID: freshURL, Name: "Doc", RedirectURIs: []string{oauthRedirect}, ExpiresAt: env.Clock.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("refresh cache: %v", err)
	}

	if err := store.PurgeStaleOAuthClients(ctx, env.System, env.Deps); err != nil {
		t.Fatalf("purge: %v", err)
	}

	for clientID, want := range map[string]bool{withGrant.ClientID: true, idle.ClientID: false, expiredURL: false, freshURL: true} {
		_, found, err := store.FindOAuthClient(ctx, env.System, clientID)
		if err != nil || found != want {
			t.Fatalf("client %s found=%v err=%v, want found=%v", clientID, found, err, want)
		}
	}
}

func TestOAuthPurgeJudgesIdleClientsByTheInjectedClock(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	client := oauthClient(t, env)
	purge := func() bool {
		t.Helper()
		if err := store.PurgeStaleOAuthClients(ctx, env.System, env.Deps); err != nil {
			t.Fatalf("purge: %v", err)
		}
		_, found, err := store.FindOAuthClient(ctx, env.System, client.ClientID)
		if err != nil {
			t.Fatalf("find: %v", err)
		}
		return found
	}

	env.Clock.Advance(24*time.Hour - time.Hour)
	if !purge() {
		t.Fatal("client was purged before its idle lifetime elapsed on the injected clock")
	}
	env.Clock.Advance(time.Hour + time.Second)
	if purge() {
		t.Fatal("client survived past its idle lifetime on the injected clock")
	}
}

func TestOAuthPurgeExpiredRecordsDropsOldCodesAndTokens(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	oauthIssued(t, env, client, alice, store.ScopeRead)

	env.Clock.Advance(31 * 24 * time.Hour)
	if err := store.PurgeExpiredOAuthRecords(ctx, env.System, env.Deps); err != nil {
		t.Fatalf("purge: %v", err)
	}

	codes, err := env.System.OAuthCodes.Count(ctx)
	tokens, tokenErr := env.System.OAuthTokens.Count(ctx)
	if err != nil || tokenErr != nil || codes != 0 || tokens != 0 {
		t.Fatalf("codes=%d tokens=%d errs=%v/%v, want both purged", codes, tokens, err, tokenErr)
	}
}

func TestOAuthRegistrationRefusesClientsBeyondTheDynamicLimit(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	for i := range 1000 {
		if _, err := store.RegisterDynamicOAuthClient(ctx, env.System, env.Deps, store.DynamicOAuthClient{Name: "bulk", RedirectURIs: []string{oauthRedirect}}); err != nil {
			t.Fatalf("registration %d refused early: %v", i, err)
		}
	}

	_, err := store.RegisterDynamicOAuthClient(ctx, env.System, env.Deps, store.DynamicOAuthClient{Name: "one too many", RedirectURIs: []string{oauthRedirect}})

	if !errors.Is(err, store.ErrOAuthRegistrationLimit) {
		t.Fatalf("error = %v, want ErrOAuthRegistrationLimit", err)
	}
}

func TestOAuthPendingRequestsAreCapped(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	client := oauthClient(t, env)
	request := oauthRequest(env, client, store.ScopeRead)
	for i := range 1000 {
		if _, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, request); err != nil {
			t.Fatalf("request %d refused early: %v", i, err)
		}
	}

	_, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, request)
	if !errors.Is(err, store.ErrOAuthRequestLimit) {
		t.Fatalf("error = %v, want ErrOAuthRequestLimit", err)
	}

	env.Clock.Advance(11 * time.Minute)
	if _, err := store.CreateOAuthAuthorizationRequest(ctx, env.System, env.Deps, request); err != nil {
		t.Fatalf("request after the pending ones expired: %v", err)
	}
}

func TestOAuthGrantRevocationNeedsAReadWriteCredentialWhetherOrNotTheGrantExists(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	client := oauthClient(t, env)
	tokens := oauthIssued(t, env, client, alice, store.ScopeRead)
	grant, found, err := env.System.OAuthGrants.FindFirst(ctx, store.OAuthGrants.Where(store.OAuthGrants.UserID.Eq(alice.ID)), store.OAuthGrants.Select(store.OAuthGrants.ID))
	if err != nil || !found {
		t.Fatalf("find grant: found=%v err=%v", found, err)
	}
	existing, _ := golem.Value(grant, store.OAuthGrants.ID).Get()
	reader := env.Caller(t, alice, store.ScopeRead)

	for name, id := range map[string]golem.UUID{"existing grant": existing, "unknown id": {}} {
		_, err := store.Mutate(ctx, reader, store.RevokeOAuthGrant, store.RevokeOAuthGrantArgs{ID: id})
		var refusal *golem.Error
		if !errors.As(err, &refusal) || refusal.Code != golem.CodeForbidden {
			t.Fatalf("%s: error = %v, want FORBIDDEN", name, err)
		}
	}
	if _, _, err := oauthAuthenticate(env, tokens.AccessToken); err != nil {
		t.Fatalf("refused revocation still revoked the token: %v", err)
	}
}

package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const viewerQuery = `query { monthlySummary(year: 2026, month: 11) { year } }`

func (f *fixture) apiKeyFor(user storetest.TestUser, scope store.Scope) (string, golem.UUID) {
	f.t.Helper()
	created, err := store.Mutate(context.Background(), f.env.Caller(f.t, user, store.ScopeReadWrite), store.CreateApiKey,
		store.CreateApiKeyArgs{Name: "test", Scope: golem.InputValueOf(scope)})
	if err != nil {
		f.t.Fatalf("create api key: %v", err)
	}
	rows, err := f.env.System.ApiKeys.FindMany(context.Background(),
		store.ApiKeys.Where(store.ApiKeys.UserID.Eq(user.ID)), store.ApiKeys.Select(store.ApiKeys.ID))
	if err != nil || len(rows) != 1 {
		f.t.Fatalf("read api key id: %d rows, error %v", len(rows), err)
	}
	id, _ := golem.Value(rows[0], store.ApiKeys.ID).Get()
	return created.Key, id
}

func TestGraphQLAcceptsJWTAndAPIKeyCredentials(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	for name, authorization := range map[string]string{"jwt": bearer(f.jwtFor(alice)), "api key": bearer(key)} {
		t.Run(name, func(t *testing.T) {
			response := f.graphQL(authorization, viewerQuery)

			if response.Code != http.StatusOK || strings.Contains(bodyOf(t, response), `"errors"`) {
				t.Fatalf("status %d body %s, want a successful GraphQL response", response.Code, bodyOf(t, response))
			}
		})
	}
}

func TestGraphQLRejectsUnacceptableCredentials(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, keyID := f.apiKeyFor(alice, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), f.env.Caller(t, alice, store.ScopeReadWrite), store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID}); err != nil {
		t.Fatalf("revoke api key: %v", err)
	}
	cases := map[string]string{
		"revoked api key":        key,
		"garbage jwt":            "not.a.jwt",
		"unknown oauth token":    "nbo_unknown",
		"unknown api key":        "nbu_unknown",
		"empty bearer value":     "",
		"unprefixed random text": "hello",
	}

	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			response := f.graphQL(bearer(token), viewerQuery)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", response.Code)
			}
			if response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("WWW-Authenticate = %q, want Bearer", response.Header().Get("WWW-Authenticate"))
			}
		})
	}
}

func TestGraphQLRejectsNonBearerAuthorizationScheme(t *testing.T) {
	f := newFixture(t)

	response := f.graphQL("Basic dXNlcjpwYXNz", viewerQuery)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestGraphQLAcceptsBearerSchemeInAnyCase(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	response := f.graphQL("bearer "+key, viewerQuery)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", response.Code, response.Body)
	}
}

func TestExpiredAPIKeyIsRejectedOnGraphQL(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)
	f.env.Clock.Advance(91 * 24 * time.Hour)

	response := f.graphQL(bearer(key), viewerQuery)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestGraphQLOffersNoSignUp(t *testing.T) {
	f := newFixture(t)

	body := bodyOf(t, f.graphQL("", `mutation { signUp(email: "bob@nabu.test", username: "bob", password: "correct horse battery") { token } }`))

	requireUnknownMutation(t, body)
}

func TestGraphQLOffersNoLogin(t *testing.T) {
	f := newFixture(t)
	f.env.AddUser(t, "alice", store.RoleMember)

	body := bodyOf(t, f.graphQL("", `mutation { login(username: "alice", password: "correct horse battery") { token } }`))

	requireUnknownMutation(t, body)
}

func requireUnknownMutation(t *testing.T, body string) {
	t.Helper()
	if strings.Contains(body, `"token"`) || !strings.Contains(body, "GraphQL field does not exist on the selected type") {
		t.Fatalf("body %s, want the mutation rejected as unknown", body)
	}
}

func TestAnonymousGraphQLRequestCanReadTheInviteCodeFormat(t *testing.T) {
	f := newFixture(t)

	response := f.graphQL("", `query { inviteCodeFormat { alphabet length groupLength } }`)

	body := bodyOf(t, response)
	if response.Code != http.StatusOK || !strings.Contains(body, `"alphabet":"ABCDEFGHJKMNPQRSTUVWXYZ"`) || strings.Contains(body, `"errors"`) {
		t.Fatalf("status %d body %s, want the invite code format without signing in", response.Code, body)
	}
}

func TestBearerAuthenticationFailureHidesCause(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	response := f.do(cancelled, http.MethodPost, "/graphql", bearer(key), f.graphQLBody(`query { __typename }`))

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
	if body := strings.TrimSpace(bodyOf(t, response)); body != "internal error" {
		t.Fatalf("body = %q, want the fixed internal error text", body)
	}
	if !strings.Contains(f.logs.String(), "bearer authentication failed") {
		t.Fatalf("log %q lacks the recorded cause", f.logs.String())
	}
}

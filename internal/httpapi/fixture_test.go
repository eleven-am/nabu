package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/gqlhandshake"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const publicURL = "https://nabu.test"

func TestMain(m *testing.M) {
	os.Exit(storetest.Run(m))
}

type fixture struct {
	t       *testing.T
	env     *storetest.Env
	handler http.Handler
	logs    *servertest.LogBuffer
	healthy bool
}

type fixtureOption func(*httpapi.Config)

func newFixture(t *testing.T, options ...fixtureOption) *fixture {
	return newFixtureWithStoreOptions(t, nil, options...)
}

func newFixtureWithStoreOptions(t *testing.T, storeOptions []storetest.Option, options ...fixtureOption) *fixture {
	t.Helper()
	env := storetest.New(t, storeOptions...)
	logs := &servertest.LogBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	graphql, err := env.App.GraphQL(httpapi.GraphQLConfig(log))
	if err != nil {
		t.Fatalf("build graphql: %v", err)
	}
	f := &fixture{t: t, env: env, logs: logs, healthy: true}
	config := httpapi.Config{
		Logger:      log,
		App:         env.App,
		System:      env.System,
		Deps:        env.Deps,
		GraphQL:     graphql.Handler(),
		MCP:         http.HandlerFunc(reachedMCP),
		MCPVerifier: oauth.NewVerifier(env.System, env.Deps, log),
		Healthy:     func() bool { return f.healthy },
	}
	for _, option := range options {
		option(&config)
	}
	f.handler = httpapi.New(config)
	return f
}

func reachedMCP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func bearer(token string) string {
	return "Bearer " + token
}

func (f *fixture) do(ctx context.Context, method, path, authorization, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	return recorder
}

func (f *fixture) get(path string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(context.Background(), http.MethodGet, path, "", "")
}

func (f *fixture) graphQL(authorization, query string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(context.Background(), http.MethodPost, "/graphql", authorization, f.graphQLBody(query))
}

func (f *fixture) graphQLBody(query string) string {
	f.t.Helper()
	body, err := gqlhandshake.Body(f.env.App.DataIncarnation().String(), query, nil)
	if err != nil {
		f.t.Fatalf("encode graphql request: %v", err)
	}
	return string(body)
}

func (f *fixture) jwtFor(user storetest.TestUser) string {
	f.t.Helper()
	row, err := f.env.System.Users.FindUnique(context.Background(), store.Users.ByID.Value(user.ID), store.Users.Select(store.Users.CredentialVersion))
	if err != nil {
		f.t.Fatalf("read credential version: %v", err)
	}
	version, _ := golem.Value(row, store.Users.CredentialVersion).Get()
	token, err := f.env.Deps.Tokens.Issue(user.ID.String(), version)
	if err != nil {
		f.t.Fatalf("issue jwt: %v", err)
	}
	return token.Value
}

func bodyOf(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	content, err := io.ReadAll(recorder.Result().Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(content)
}

func resourceMetadataChallenge() string {
	return `resource_metadata="` + publicURL + `/.well-known/oauth-protected-resource/mcp"`
}

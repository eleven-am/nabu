package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	sdk "github.com/eleven-am/isis-sdk/go"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	browserAdminScope = "nabu:browser.admin"
	browserWriteScope = "nabu:browser.write"
)

func TestIsisBrowserAdminUsesTheCurrentSessionScopes(t *testing.T) {
	f, issuer := newIsisProxyFixture(t, proxyAuth())
	for _, test := range []struct {
		name       string
		credential sdk.Credential
		scopes     []string
		role       store.Role
		recorded   store.Role
	}{
		{"browser write and admin", sdk.CredentialSession, []string{browserWriteScope, browserAdminScope}, store.RoleAdmin, store.RoleAdmin},
		{"OAuth with admin scope", sdk.CredentialOAuth, []string{browserWriteScope, browserAdminScope}, store.RoleMember, store.RoleAdmin},
		{"key with admin scope", sdk.CredentialUserKey, []string{browserWriteScope, browserAdminScope}, store.RoleMember, store.RoleAdmin},
		{"browser write after revocation", sdk.CredentialSession, []string{browserWriteScope}, store.RoleMember, store.RoleMember},
		{"browser read and admin", sdk.CredentialSession, []string{"nabu:browser.read", browserAdminScope}, store.RoleMember, store.RoleMember},
		{"MCP write and admin on GraphQL", sdk.CredentialSession, []string{"nabu:write", browserAdminScope}, store.RoleMember, store.RoleMember},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertion := isisGraphQLAssertion(issuer, test.credential, test.scopes...)
			response := f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: assertion},
				f.graphQLBody(`query { viewer { id username email role effectiveRole createdAt updatedAt } mailSettings { host } }`))

			require.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Data struct {
					Viewer struct {
						ID, Username, Email, CreatedAt, UpdatedAt string
						Role, EffectiveRole                       store.Role
					}
				}
				Errors []json.RawMessage
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.NotEmpty(t, result.Data.Viewer.ID)
			require.Equal(t, "ada", result.Data.Viewer.Username)
			require.Equal(t, "ada@example.test", result.Data.Viewer.Email)
			require.NotEmpty(t, result.Data.Viewer.CreatedAt)
			require.NotEmpty(t, result.Data.Viewer.UpdatedAt)
			if test.role == store.RoleAdmin {
				require.Empty(t, result.Errors)
			} else {
				require.Len(t, result.Errors, 1)
				require.Contains(t, string(result.Errors[0]), "mailSettings is for administrators")
			}
			require.Equal(t, test.role, result.Data.Viewer.EffectiveRole)
			require.Equal(t, test.recorded, result.Data.Viewer.Role)
			require.Equal(t, test.recorded, userBySubject(t, f, "isis-user-1").role)
		})
	}
}

func TestIsisDoesNotBootstrapAnAdminWithoutTheAdminScope(t *testing.T) {
	auth := proxyAuth()
	auth.AdminGroup = ""
	f, issuer := newIsisProxyFixture(t, auth)
	assertion := isisGraphQLAssertion(issuer, sdk.CredentialSession, browserWriteScope)

	requireAnswered(t, f.send(http.MethodPost, "/graphql", map[string]string{config.IsisAssertionHeader: assertion}, f.graphQLBody(viewerQuery)))
	require.Equal(t, store.RoleMember, userBySubject(t, f, "isis-user-1").role)
}

func TestIsisMCPWriteDoesNotInheritAStoredAdminRoleOrRequireTheLegacyGroup(t *testing.T) {
	authSettings := proxyAuth()
	authSettings.RequiredGroup = "nabu-users"
	f, issuer := newIsisProxyFixture(t, authSettings, func(c *httpapi.Config) {
		c.MCP = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := httpapi.PrincipalOfToken(auth.TokenInfoFromContext(r.Context()))
			require.True(t, ok)
			actor, err := store.ResolveActor(r.Context(), c.System, principal)
			require.NoError(t, err)
			require.Equal(t, store.RoleMember, actor.Role)
			require.Equal(t, store.ScopeReadWrite, actor.Scope)
			w.WriteHeader(http.StatusNoContent)
		})
	})
	user := f.env.AddUserWithEmail(t, "ada", store.RoleAdmin, "ada@example.test")
	assertion := issuer.AssertionBoundTo(publicURL, sdk.Caller{
		Subject: "isis-user-1", Kind: sdk.SubjectUser, Credential: sdk.CredentialOAuth,
		Scopes: []string{"nabu:write", browserAdminScope}, Person: &sdk.Person{Email: "ada@example.test", EmailVerified: true},
	}, http.MethodPost, publicURL+"/mcp")

	response := f.send(http.MethodPost, "/mcp", map[string]string{config.IsisAssertionHeader: assertion}, "{}")

	require.Equal(t, http.StatusNoContent, response.Code, bodyOf(t, response))
	require.Equal(t, store.RoleAdmin, userRow(t, f, user.ID).role)
}

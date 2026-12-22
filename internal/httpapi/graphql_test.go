package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
)

func TestGraphQLInternalErrorHidesCause(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.startConnection(alice)
	f.env.Bank.Fail("/auth", ebfake.Fault{Status: http.StatusInternalServerError, Body: upstreamSecret})
	f.env.Clock.Advance(store.BankConnectionCooldown)

	response := f.graphQL(bearer(f.jwtFor(alice)), `mutation { startBankConnection(aspspName: "Boursorama", country: "FR") { authorizationUrl } }`)

	body := bodyOf(t, response)
	if !strings.Contains(body, "INTERNAL_SERVER_ERROR") {
		t.Fatalf("body %s, want an INTERNAL_SERVER_ERROR response", body)
	}
	if strings.Contains(body, upstreamSecret) {
		t.Fatalf("response leaks the upstream body: %s", body)
	}
	if !strings.Contains(f.logs.String(), "graphql internal error") {
		t.Fatalf("log %q lacks the reported internal error", f.logs.String())
	}
}

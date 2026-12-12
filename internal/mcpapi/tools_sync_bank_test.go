package mcpapi_test

import (
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestRequestSyncAcceptsOneBankConnection(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	env.ConfigureBanking(t)
	aliceLedger := seedLedger(t, env, alice, "Alice checking")
	bobLedger := seedLedger(t, env, bob, "Bob checking")
	c := connect(t, env, alice, store.ScopeReadWrite)

	var requested struct {
		Run struct {
			Status string `json:"status"`
		} `json:"run"`
	}
	c.succeed(t, "request_sync", map[string]any{"bank_session_id": aliceLedger.sessionID.String()}, &requested)
	refusedForeign := c.refused(t, "request_sync", map[string]any{"bank_session_id": bobLedger.sessionID.String()})
	refusedMalformed := c.refused(t, "request_sync", map[string]any{"bank_session_id": "not-an-id"})

	if requested.Run.Status != "queued" {
		t.Errorf("request_sync for alice's bank returned %+v, want a queued run", requested.Run)
	}
	if !strings.Contains(refusedForeign, "no active bank connection") {
		t.Errorf("request_sync for bob's bank: %q, want the no-active-connection refusal", refusedForeign)
	}
	if !strings.Contains(refusedMalformed, "bank_session_id") {
		t.Errorf("request_sync with a malformed id: %q, want it to name bank_session_id", refusedMalformed)
	}
}

package mcpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (c *client) document(t *testing.T, tool string, arguments map[string]any) (*mcp.ResourceContents, documentInfo) {
	t.Helper()
	result, err := c.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("%s returned an error or %d contents: %+v", tool, len(result.Content), result.Content)
	}
	embedded, ok := result.Content[0].(*mcp.EmbeddedResource)
	if !ok {
		t.Fatalf("%s returned %T, want an embedded resource", tool, result.Content[0])
	}
	var info documentInfo
	body, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("re-encode %s output: %v", tool, err)
	}
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("decode %s output %s: %v", tool, body, err)
	}
	return embedded.Resource, info
}

type documentInfo struct {
	Filename  string `json:"filename"`
	MIMEType  string `json:"mime_type"`
	SizeBytes int    `json:"size_bytes"`
}

func requirePDFResource(t *testing.T, tool string, resource *mcp.ResourceContents, info documentInfo, filename string) {
	t.Helper()
	if resource.MIMEType != "application/pdf" || !bytes.HasPrefix(resource.Blob, []byte("%PDF")) {
		t.Errorf("%s: resource %s with %d bytes is not a PDF", tool, resource.MIMEType, len(resource.Blob))
	}
	if info.Filename != filename || info.SizeBytes != len(resource.Blob) || !strings.HasSuffix(resource.URI, filename) {
		t.Errorf("%s: described as %+v at %s, want %s of %d bytes", tool, info, resource.URI, filename, len(resource.Blob))
	}
}

func TestStatementsAndReceiptsComeBackAsEmbeddedPDFs(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-03", amount: "148.00", direction: store.DirectionDebit, merchant: "EDF"})
	c := connect(t, env, alice, store.ScopeRead)
	eventID := listNovember(t, c, nil)[0].EventID

	resource, info := c.document(t, "get_statement", map[string]any{"from": "2026-11-01", "to": "2026-11-30"})
	requirePDFResource(t, "all accounts", resource, info, "nabu-statement-all-accounts-2026-11.pdf")
	resource, info = c.document(t, "get_statement", map[string]any{"from": "2026-11-01", "to": "2026-11-30", "account_id": l.accountID.String()})
	requirePDFResource(t, "one account", resource, info, "nabu-statement-boursorama-2026-11.pdf")
	resource, info = c.document(t, "get_receipt", map[string]any{"event_id": eventID})
	requirePDFResource(t, "receipt", resource, info, "nabu-receipt-edf-2026-11-03-148-00-"+eventID[:4]+".pdf")
}

func TestDocumentToolsRefuseABadPeriodAndAnotherUsersRows(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-03", amount: "148.00", direction: store.DirectionDebit, merchant: "EDF"})
	eventID := listNovember(t, connect(t, env, alice, store.ScopeRead), nil)[0].EventID
	c := connect(t, env, bob, store.ScopeRead)

	if text := c.refused(t, "get_statement", map[string]any{"from": "2026-11-30", "to": "2026-11-01"}); !strings.Contains(text, "the period must end on or after its first day") {
		t.Errorf("backwards period refused with %q", text)
	}
	if text := c.refused(t, "get_statement", map[string]any{"from": "2026-11-01", "to": "2026-11-30", "account_id": l.accountID.String()}); !strings.Contains(text, "the account does not exist") {
		t.Errorf("another user's account refused with %q", text)
	}
	if text := c.refused(t, "get_receipt", map[string]any{"event_id": eventID}); !strings.Contains(text, "the transaction does not exist") {
		t.Errorf("another user's transaction refused with %q", text)
	}
}

func TestStatementToolsRefuseAPeriodLongerThan366Days(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	c := connect(t, env, alice, store.ScopeRead)

	for name, arguments := range map[string]map[string]any{
		"all accounts": {"from": "2025-01-01", "to": "2026-01-02"},
		"one account":  {"from": "2025-01-01", "to": "2026-01-02", "account_id": l.accountID.String()},
	} {
		if text := c.refused(t, "get_statement", arguments); !strings.Contains(text, "the period must not exceed 366 days") {
			t.Errorf("%s statement refused with %q", name, text)
		}
	}
}

func TestDeclaredPDFsAreEmbeddedAndCallerScoped(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	ledger := seedLedger(t, env, alice, "Checking")
	ledger.post(t, env, booking{external: "t1", date: "2026-11-03", amount: "148.00", direction: store.DirectionDebit, merchant: "EDF"})
	legacy := connect(t, env, alice, store.ScopeReadWrite)
	eventID := listNovember(t, legacy, nil)[0].EventID
	tabID := addTestTab(t, legacy, eventID)
	c := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, alice, store.ScopeRead))

	receipt, info := c.document(t, "get_receipt", map[string]any{"event_id": eventID})
	requirePDFResource(t, "receipt", receipt, info, "nabu-receipt-edf-2026-11-03-148-00-"+eventID[:4]+".pdf")
	statement, info := c.document(t, "get_statement", map[string]any{"from": "2026-11-01", "to": "2026-11-30"})
	requirePDFResource(t, "statement", statement, info, "nabu-statement-all-accounts-2026-11.pdf")
	tab, info := c.document(t, "get_tab_pdf", map[string]any{"tab_id": tabID})
	requirePDFResource(t, "tab", tab, info, "nabu-tab-trip.pdf")
	foreign := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, bob, store.ScopeRead))
	if !foreign.call(t, "get_receipt", map[string]any{"event_id": eventID}).failed ||
		!foreign.call(t, "get_tab_pdf", map[string]any{"tab_id": tabID}).failed {
		t.Fatal("declared documents disclosed another user's data")
	}
}

func addTestTab(t *testing.T, client *client, eventID string) string {
	t.Helper()
	var result struct{ Tab struct{ ID string } }
	client.succeed(t, "create_tab", map[string]any{"name": "Trip"}, &result)
	client.succeed(t, "add_to_tab", map[string]any{"tab_id": result.Tab.ID, "event_ids": []string{eventID}}, &result)
	return result.Tab.ID
}

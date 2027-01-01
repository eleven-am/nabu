package mcpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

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

func TestDeclaredPDFsAreEmbeddedAndCallerScoped(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	ledger := seedLedger(t, env, alice, "Checking")
	ledger.post(t, env, booking{external: "t1", date: "2026-11-03", amount: "148.00", direction: store.DirectionDebit, merchant: "EDF"})
	writer := connectDeclaredHandler(t, newFixtureWriteHandler(t, env), apiKeyPrincipal(t, env, alice, store.ScopeReadWrite))
	eventID := listNovember(t, writer, nil)[0].EventID
	tabID := addTestTab(t, writer, eventID)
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
	created, err := callDeclaredWrite(t, client, "create_tab", "tab", map[string]any{"name": "Trip"})
	require.NoError(t, err)
	require.False(t, created.IsError)
	var result struct{ Tab struct{ ID string } }
	data, err := json.Marshal(created.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &result))
	requireCommittedWrite(t, client, "add_to_tab", "tab-member", map[string]any{"tab_id": result.Tab.ID, "event_ids": []string{eventID}})
	return result.Tab.ID
}

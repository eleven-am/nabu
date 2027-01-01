package mcpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestMountedMCPReplaysTheReceiptOnlyForTheOriginalUserAndInput(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "alice", store.RoleMember)
	other := env.AddUser(t, "bob", store.RoleMember)
	endpoint := mountDeclaredMCP(t, env)
	first := receiptSession(t, env, owner, endpoint, "first")
	second := receiptSession(t, env, owner, endpoint, "second")
	unrelated := receiptSession(t, env, other, endpoint, "other")
	const requestID = "fixture:write-1"
	params := categoryWriteParams(requestID, "Fixture category")

	original, err := first.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, original.IsError, "%+v", original.Content)
	receipt := receiptMetadata(t, original)
	require.Equal(t, "committed", receipt.State)
	require.NotEmpty(t, receipt.Receipt)

	replayed, err := first.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, replayed.IsError, "%+v", replayed.Content)
	require.Equal(t, receipt, receiptMetadata(t, replayed))
	require.Nil(t, replayed.StructuredContent)

	changed, err := second.CallTool(t.Context(), categoryWriteParams(requestID, "Changed input"))
	require.NoError(t, err)
	require.True(t, changed.IsError)
	require.Equal(t, "CONFLICT", receiptMetadata(t, changed).Code)

	otherCredential, err := second.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, otherCredential.IsError, "%+v", otherCredential.Content)
	require.Nil(t, otherCredential.StructuredContent)
	require.Equal(t, receipt, receiptMetadata(t, otherCredential))

	otherTool, err := first.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_tab", Arguments: map[string]any{
		"name": "Changed tool", store.MCPRequestID: requestID,
	}})
	require.NoError(t, err)
	require.True(t, otherTool.IsError)
	require.Equal(t, "CONFLICT", receiptMetadata(t, otherTool).Code)

	otherUser, err := unrelated.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, otherUser.IsError, "%+v", otherUser.Content)
	require.NotEqual(t, receipt.Receipt, receiptMetadata(t, otherUser).Receipt)

	count, err := env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
}

func TestMountedMCPConcurrentRetriesCommitOnce(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "alice", store.RoleMember)
	session := receiptSession(t, env, owner, mountDeclaredMCP(t, env), "writer")
	start := make(chan struct{})
	type attempt struct {
		result *mcp.CallToolResult
		err    error
	}
	answers := make(chan attempt, 2)
	for range 2 {
		go func() {
			<-start
			result, err := session.CallTool(t.Context(), categoryWriteParams("concurrent-retry", "One category"))
			answers <- attempt{result: result, err: err}
		}()
	}
	close(start)
	var receipts []writeReceiptMetadata
	for range 2 {
		outcome := <-answers
		require.NoError(t, outcome.err)
		require.False(t, outcome.result.IsError, "%+v", outcome.result.Content)
		receipts = append(receipts, receiptMetadata(t, outcome.result))
	}
	require.Equal(t, "committed", receipts[0].State)
	require.NotEmpty(t, receipts[0].Receipt)
	require.Equal(t, receipts[0], receipts[1])
	count, err := env.System.Categories.Count(t.Context(), store.Categories.Where(golem.All[store.Category]()))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestMountedMCPCatalogRequiresAValidRequestIDOnEveryWrite(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "admin", store.RoleAdmin)
	session := receiptSession(t, env, owner, mountDeclaredMCP(t, env), "writer")

	catalog, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	writes := []string{
		"add_to_tab", "assign_category", "create_category", "create_tab", "delete_category", "dismiss_recurring",
		"link_payee", "mark_recurring", "remove_from_tab", "request_sync", "reset_category", "restore_recurring",
		"revoke_invite", "start_bank_connection", "update_category",
	}
	var found []string
	for _, tool := range catalog.Tools {
		if tool.Annotations == nil || tool.Annotations.ReadOnlyHint {
			continue
		}
		raw, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		var schema struct {
			Required   []string
			Properties map[string]struct {
				Description string
				Pattern     string
				MaxLength   int
			}
		}
		require.NoError(t, json.Unmarshal(raw, &schema))
		require.Contains(t, schema.Required, store.MCPRequestID, tool.Name)
		property := schema.Properties[store.MCPRequestID]
		require.NotEmpty(t, property.Description, tool.Name)
		require.Equal(t, store.MCPRequestIDPattern, property.Pattern, tool.Name)
		require.Equal(t, store.MCPRequestIDMaxLength, property.MaxLength, tool.Name)
		found = append(found, tool.Name)
	}
	require.ElementsMatch(t, writes, found)

	for _, invalid := range []any{"", ".leading-dot", "has spaces", "é", strings.Repeat("x", store.MCPRequestIDMaxLength+1), 42, nil} {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_category", Arguments: map[string]any{
			"name": "Invalid request", "color": "ash", store.MCPRequestID: invalid,
		}})
		require.NoError(t, err)
		require.True(t, result.IsError, "accepted request_id %q", invalid)
		require.Equal(t, "BAD_USER_INPUT", receiptMetadata(t, result).Code)
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "create_category", Arguments: map[string]any{"name": "Missing request", "color": "ash"},
		Meta: mcp.Meta{"nabu/write-key": "legacy-key", store.MCPRequestID: "metadata-only"},
	})
	require.NoError(t, err)
	require.True(t, result.IsError)
	require.Equal(t, "BAD_USER_INPUT", receiptMetadata(t, result).Code)
	count, err := env.System.MCPWriteReceipts.Count(t.Context(), store.MCPWriteReceipts.Where(golem.All[store.MCPWriteReceipt]()))
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestMountedMCPFailedWriteLeavesTheRetryIDFree(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "alice", store.RoleMember)
	session := receiptSession(t, env, owner, mountDeclaredMCP(t, env), "writer")
	const key = "category-retry-after-failure"

	failed, err := session.CallTool(t.Context(), categoryWriteParams(key, ""))
	require.NoError(t, err)
	require.True(t, failed.IsError)
	count, err := env.System.MCPWriteReceipts.Count(t.Context(), store.MCPWriteReceipts.Where(golem.All[store.MCPWriteReceipt]()))
	require.NoError(t, err)
	require.Zero(t, count)

	applied, err := session.CallTool(t.Context(), categoryWriteParams(key, "Fixed fixture category"))
	require.NoError(t, err)
	require.False(t, applied.IsError, "%+v", applied.Content)
	require.Equal(t, "committed", receiptMetadata(t, applied).State)
}

func TestMCPReceiptCleanupRemovesOnlyExpiredRows(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	for _, entry := range []struct {
		key     string
		expires time.Time
	}{
		{"expired", now},
		{"retained", now.Add(time.Second)},
	} {
		_, err := env.System.MCPWriteReceipts.Create(t.Context(), store.MCPWriteReceipts.Create(
			store.MCPWriteReceipts.UserID.Create(owner.ID), store.MCPWriteReceipts.KeyHash.Create(entry.key),
			store.MCPWriteReceipts.Credential.Create("fixture"), store.MCPWriteReceipts.Binding.Create("fixture"),
			store.MCPWriteReceipts.CreatedAt.Create(now.Add(-time.Hour)), store.MCPWriteReceipts.ExpiresAt.Create(entry.expires),
		))
		require.NoError(t, err)
	}
	require.NoError(t, store.PurgeExpiredMCPRecords(t.Context(), env.System, env.Deps))
	rows, err := env.System.MCPWriteReceipts.FindMany(t.Context(), store.MCPWriteReceipts.Select(store.MCPWriteReceipts.KeyHash))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	key, ok := golem.Value(rows[0], store.MCPWriteReceipts.KeyHash).Get()
	require.True(t, ok)
	require.Equal(t, "retained", key)
}

type writeReceiptMetadata struct {
	State   string
	Receipt string
	Code    string
}

func receiptMetadata(t *testing.T, result *mcp.CallToolResult) writeReceiptMetadata {
	t.Helper()
	raw, err := json.Marshal(result.Meta["golem"])
	require.NoError(t, err)
	var metadata writeReceiptMetadata
	require.NoError(t, json.Unmarshal(raw, &metadata))
	return metadata
}

func receiptSession(t *testing.T, env *storetest.Env, user storetest.TestUser, endpoint, name string) *mcp.ClientSession {
	t.Helper()
	key, err := store.Mutate(t.Context(), env.Caller(t, user, store.ScopeReadWrite), store.CreateApiKey, store.CreateApiKeyArgs{
		Name: name, Scope: golem.InputValueOf(store.ScopeReadWrite),
	})
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "receipt-fixture"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: &http.Client{Transport: mountedMCPBearer(key.Key)}, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestMountedMCPBankStartReplayReturnsThePollableRequestID(t *testing.T) {
	env := storetest.New(t, storetest.WithAuth(storetest.BuiltinAuth()))
	owner := env.AddUser(t, "alice", store.RoleMember)
	session := receiptSession(t, env, owner, mountDeclaredMCP(t, env), "bank writer")
	params := &mcp.CallToolParams{Name: "start_bank_connection", Arguments: map[string]any{
		"aspsp_name": "Fixture Bank", "country": "FR", store.MCPRequestID: "bank-start-1",
	}}

	first, err := session.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, first.IsError, "%+v", first.Content)
	retry, err := session.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, retry.IsError, "%+v", retry.Content)
	receipt := receiptMetadata(t, retry)
	require.Equal(t, "committed", receipt.State)
	require.NotEmpty(t, receipt.Receipt)
	require.Equal(t, receiptMetadata(t, first), receipt)

	status, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "bank_connection_status", Arguments: map[string]any{
		"request_id": receipt.Receipt,
	}})
	require.NoError(t, err)
	require.False(t, status.IsError, "%+v", status.Content)
	raw, err := json.Marshal(status.StructuredContent)
	require.NoError(t, err)
	var job struct {
		RequestID string `json:"request_id"`
		State     string
	}
	require.NoError(t, json.Unmarshal(raw, &job))
	require.Equal(t, receipt.Receipt, job.RequestID)
	require.Equal(t, "queued", job.State)
	count, err := env.System.MCPBankRequests.Count(t.Context(), store.MCPBankRequests.Where(golem.All[store.MCPBankRequest]()))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

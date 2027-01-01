package store

import "github.com/eleven-am/golem/go/golem"

var mcpAdminTools = map[string]struct{}{
	"list_invites": {},
}

// MCPToolRequiresAdmin reports which declared tools require admin at discovery and call.
func MCPToolRequiresAdmin(name string) bool {
	_, required := mcpAdminTools[name]
	return required
}

// DefineOperations registers the fixed operations that nabu exposes through MCP.
// Sync status uses JSON wire to enforce the bounds of its optional integer limit.
func DefineOperations(operations *golem.Operations) {
	golem.MCPDocument(operations, "internal/store/tools/create_category.graphql", "CreateCategory",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Create category", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_categories.graphql", "ListCategories",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List categories", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)

	golem.MCPDocument(operations, "internal/store/tools/list_transactions.graphql", "ListTransactions",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List transactions", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_transaction_bank_lines.graphql", "ListTransactionBankLines",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List transaction bank lines", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_banks.graphql", "ListBanks",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List banks", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: true,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/sync_status.graphql", "SyncStatus",
		golem.MCPDocumentOptions(golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Sync status", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
			golem.MCPJSONWire(), golem.MCPIntegerRange("limit", 1, 20),
		),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_invites.graphql", "ListInvites",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List invites", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
}

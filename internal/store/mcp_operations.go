package store

import "github.com/eleven-am/golem/go/golem"

// DefineOperations registers the fixed operations that nabu exposes through MCP.
func DefineOperations(operations *golem.Operations) {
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
}

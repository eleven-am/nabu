package store

import (
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

var mcpWriteTools = []string{
	"add_to_tab", mcpAssignCategory, "create_category", "create_tab", "delete_category", "dismiss_recurring",
	linkPayeeOperation, "mark_recurring", "remove_from_tab", "request_sync", mcpResetCategory, "restore_recurring",
	"revoke_invite", "start_bank_connection", "update_category",
}

// MCPWriteToolNames returns the declared mutations that require consent and write scope.
func MCPWriteToolNames() []string { return slices.Clone(mcpWriteTools) }

var mcpAdminTools = map[string]struct{}{
	"list_invites":  {},
	"revoke_invite": {},
}

// MCPToolRequiresAdmin reports which declared tools require admin at discovery and call.
func MCPToolRequiresAdmin(name string) bool {
	_, required := mcpAdminTools[name]
	return required
}

// DefineOperations registers the operations that nabu exposes through MCP.
// Sync status uses JSON wire to enforce the bounds of its optional integer limit.
func DefineOperations(operations *golem.Operations) {
	golem.Output[MCPBankStatus](operations, "MCPBankStatus")
	golem.Mutation(operations, "request_id", MCPStartBankConnection,
		golem.MCP("start_bank_connection", "Queue a bank authorization. Use bank_connection_status with the returned request ID to retrieve the address."),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Start bank connection", ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}),
	)
	golem.Query(operations, "bankAuthorization", MCPBankConnectionStatus,
		golem.MCP("bank_connection_status", "Check a bank authorization request and retrieve its address when ready.", golem.MCPFlatResponse()),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Check bank connection request", ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.Output[MCPDocument](operations, "MCPDocument")
	golem.Output[MCPDocumentResource](operations, "MCPDocumentResource")
	golem.Mutation(operations, "appliedAssigned", MCPAssignCategory, golem.MCP(mcpAssignCategory, "Assign a category to a caller-owned transaction or paid payee."),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Assign category", ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.Mutation(operations, "appliedReset", MCPResetCategory, golem.MCP(mcpResetCategory, "Restore automatic categorisation for a caller-owned transaction or payee."),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Reset category", ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.MCPDocument(operations, "internal/store/tools/delete_category.graphql", "DeleteCategory",
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Delete category", ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false, OpenWorldHint: false}),
	)
	golem.MCPDocument(operations, "internal/store/tools/add_to_tab.graphql", "AddToTab",
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Add transactions to tab", ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.MCPDocument(operations, "internal/store/tools/remove_from_tab.graphql", "RemoveFromTab",
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Remove transactions from tab", ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.MCPDocument(operations, "internal/store/tools/request_sync.graphql", "RequestSync",
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Request bank synchronisation", ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}),
	)
	golem.Query(operations, "transactionPDF", MCPReceipt,
		golem.MCP("get_receipt", "Render a caller-owned transaction receipt as an embedded PDF.", golem.MCPFlatResponse(), golem.MCPEmbeddedResource("application/pdf")),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Get transaction receipt", ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.Query(operations, "tabPDF", MCPTabPDF,
		golem.MCP("get_tab_pdf", "Render a caller-owned tab and its transactions as an embedded PDF.", golem.MCPFlatResponse(), golem.MCPEmbeddedResource("application/pdf")),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Get tab PDF", ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.Query(operations, "statementPDF", MCPStatement,
		golem.MCP("get_statement", "Render a statement for one or all caller-owned accounts as an embedded PDF.", golem.MCPFlatResponse(), golem.MCPEmbeddedResource("application/pdf")),
		golem.MCPMetadata(golem.MCPToolMetadata{Title: "Get account statement", ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}),
	)
	golem.MCPDocument(operations, "internal/store/tools/create_category.graphql", "CreateCategory",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Create category", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/update_category.graphql", "UpdateCategory",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Update category", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/create_tab.graphql", "CreateTab",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Create tab", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/revoke_invite.graphql", "RevokeInvite",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Revoke invitation", ReadOnlyHint: false, DestructiveHint: true,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/mark_recurring.graphql", "MarkRecurring",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Mark recurring charge", ReadOnlyHint: false, DestructiveHint: true,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/dismiss_recurring.graphql", "DismissRecurring",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Dismiss recurring charge", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/restore_recurring.graphql", "RestoreRecurring",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Restore recurring charge", ReadOnlyHint: false, DestructiveHint: false,
			IdempotentHint: false, OpenWorldHint: false,
		}),
	)
	golem.Mutation(operations, "linked", LinkPayeeByName,
		golem.MCP(linkPayeeOperation, "File payments of one of the caller's payees under another and queue a ledger regroup."),
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Link payees", ReadOnlyHint: false, DestructiveHint: true,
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
	golem.MCPDocument(operations, "internal/store/tools/list_tabs.graphql", "ListTabs",
		golem.MCPDocumentOptions(golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List tabs", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}), golem.MCPFlatResponse()),
	)
	golem.MCPDocument(operations, "internal/store/tools/monthly_summary.graphql", "MonthlySummary",
		golem.MCPDocumentOptions(golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Monthly summary", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}), golem.MCPFlatResponse()),
	)
	golem.MCPDocument(operations, "internal/store/tools/recurring_charges.graphql", "RecurringCharges",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Recurring charges", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_bank_connections.graphql", "ListBankConnections",
		golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List bank connections", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}),
	)
	golem.MCPDocument(operations, "internal/store/tools/get_balance_history.graphql", "GetBalanceHistory",
		golem.MCPDocumentOptions(golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "Get balance history", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}), golem.MCPReadComplexity(balanceHistoryMCPComplexity)),
	)
	golem.MCPDocument(operations, "internal/store/tools/list_accounts.graphql", "ListAccounts",
		golem.MCPDocumentOptions(golem.MCPMetadata(golem.MCPToolMetadata{
			Title: "List accounts", ReadOnlyHint: true, DestructiveHint: false,
			IdempotentHint: true, OpenWorldHint: false,
		}), golem.MCPReadComplexity(accountListMCPComplexity)),
	)
}

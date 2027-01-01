package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

const (
	mcpAssignCategory = "assign_category"
	mcpResetCategory  = "reset_category"
)

// MCPCategoryTarget identifies exactly one paid payee by name or one transaction.
type MCPCategoryTarget struct {
	// Payee identifies the paid payee by name or key.
	Payee golem.InputValue[string]
	// EventID identifies the transaction.
	EventID golem.InputValue[golem.UUID] `golem:"graphql=event_id"`
}

// MCPAssignCategoryArgs select a target and optional category.
type MCPAssignCategoryArgs struct {
	// Payee identifies the paid payee by name or key.
	Payee golem.InputValue[string]
	// EventID identifies the transaction.
	EventID golem.InputValue[golem.UUID] `golem:"graphql=event_id"`
	// CategoryID selects the category. A payee assignment requires it.
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=category_id"`
}

// MCPAssignCategory applies the category and its immediate ledger projection.
func MCPAssignCategory(ctx context.Context, caller *Caller[Principal], args MCPAssignCategoryArgs) (bool, error) {
	userID, err := writableLedgerUser(ctx, mcpAssignCategory)
	if err != nil {
		return false, err
	}
	category, assigned := args.CategoryID.Get()
	_, _, err = commitLedgerChange(ctx, caller, userID, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		scope, err := mcpCategoryScope(ctx, tx, userID, mcpAssignCategory, MCPCategoryTarget{Payee: args.Payee, EventID: args.EventID})
		if err != nil {
			return err
		}
		chosen := golem.Null[golem.UUID]{Value: category, Valid: assigned}
		if err := validateCategoryAssignment(scope, chosen); err != nil {
			return err
		}
		return assignCategoryAndProject(ctx, tx, userID, scope, chosen)
	})
	return err == nil, err
}

// MCPResetCategory clears a category choice and schedules a ledger regroup.
func MCPResetCategory(ctx context.Context, caller *Caller[Principal], args MCPCategoryTarget) (bool, error) {
	return correctLedger(ctx, caller, mcpResetCategory, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		scope, err := mcpCategoryScope(ctx, tx, userID, mcpResetCategory, args)
		if err != nil {
			return err
		}
		return resetScopedCategory(ctx, tx, userID, scope)
	})
}

func mcpCategoryScope(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, operation string, args MCPCategoryTarget) (categoryScope, error) {
	scope := CategoryScopeInput{EventID: args.EventID}
	if name, present := args.Payee.Get(); present && name != "" {
		if _, event := args.EventID.Get(); event {
			return categoryScopeOf(operation, CategoryScopeInput{PayeeKey: args.Payee, EventID: args.EventID})
		}
		key, err := payeeKeyNamedIn(ctx, tx, userID, PayeeNamedArgs{Operation: operation, Name: name, Field: "payee"})
		if err != nil {
			return categoryScope{}, err
		}
		scope.PayeeKey = golem.InputValueOf(key)
	}
	return categoryScopeOf(operation, scope)
}

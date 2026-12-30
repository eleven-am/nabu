package mcpapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type declaredTransactionResult struct {
	Feed struct {
		Transactions []struct {
			EventID          string `json:"event_id"`
			AccountDirection struct {
				Direction string `json:"direction"`
			} `json:"account_direction"`
			BankLineCount struct {
				Records int `json:"records"`
			} `json:"bank_line_count"`
		} `json:"transactions"`
		NextCursor *string `json:"next_cursor"`
	} `json:"transaction_feed"`
}

func TestDeclaredListTransactionsUsesAccountDirectionAndBoundCursor(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	current := seedLedger(t, env, alice, "Checking")
	savings := current.savings(t, env, "FR76savings")
	current.send(t, env, enablebanking.TransactionEntry{
		EntryReference: "move-out", Status: "BOOK", BookingDate: "2026-11-03",
		TransactionAmount: enablebanking.Amount{Amount: "200.00", Currency: "EUR"}, CreditDebitIndicator: "DBIT",
		RemittanceInfo: enablebanking.FlexString("VIR SEPA Epargne"), Creditor: &enablebanking.Party{Name: "Me"},
		CreditorAccount: &enablebanking.AccountIdentifier{IBAN: "FR76savings"},
	})
	savings.post(t, env, booking{external: "move-in", date: "2026-11-03", amount: "200.00", direction: store.DirectionCredit, merchant: "Me"})
	current.post(t, env, booking{external: "debit", date: "2026-11-01", amount: "2.00", direction: store.DirectionDebit, merchant: "Shop"})
	principal := apiKeyPrincipal(t, env, alice, store.ScopeRead)
	declared := connectDeclaredMCP(t, env, principal)
	legacy := connectPrincipal(t, env, principal)

	args := map[string]any{
		"from": "2026-11-01", "to": "2026-11-30", "account_id": current.accountID.String(),
		"direction": "DBIT", "limit": 1,
	}
	want := transactionsOn(t, legacy, args)
	require.Len(t, want.Transactions, 1)
	var got declaredTransactionResult
	declared.succeed(t, "list_transactions", args, &got)
	require.Len(t, got.Feed.Transactions, 1)
	move := got.Feed.Transactions[0]
	require.Equal(t, want.Transactions[0].EventID, move.EventID)
	require.Equal(t, "DBIT", move.AccountDirection.Direction)
	require.Equal(t, 2, move.BankLineCount.Records)
	checkDeclaredBankLines(t, declared, move.EventID, want)
	require.NotNil(t, got.Feed.NextCursor)

	other := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, bob, store.ScopeRead))
	args["cursor"] = *got.Feed.NextCursor
	require.True(t, other.call(t, "list_transactions", args).failed)
	var next declaredTransactionResult
	declared.succeed(t, "list_transactions", args, &next)
	require.Len(t, next.Feed.Transactions, 1)
	require.NotEqual(t, move.EventID, next.Feed.Transactions[0].EventID)
	require.Nil(t, next.Feed.NextCursor)
	args["cursor"] = want.NextCursor
	require.True(t, declared.call(t, "list_transactions", args).failed)

	delete(args, "cursor")
	args["account_id"] = savings.accountID.String()
	args["direction"] = "CRDT"
	var credit declaredTransactionResult
	declared.succeed(t, "list_transactions", args, &credit)
	require.Len(t, credit.Feed.Transactions, 1)
	require.Equal(t, move.EventID, credit.Feed.Transactions[0].EventID)
	require.Equal(t, "CRDT", credit.Feed.Transactions[0].AccountDirection.Direction)
}

type declaredBankLineResult struct {
	Page struct {
		Lines []struct {
			ID string `json:"id"`
		} `json:"bank_lines"`
		Next *string `json:"next_cursor"`
	} `json:"bank_line_page"`
}

func checkDeclaredBankLines(t *testing.T, declared *client, eventID string, want transactionPage) {
	t.Helper()
	args := map[string]any{"event_id": eventID, "limit": 1}
	var first, last declaredBankLineResult
	declared.succeed(t, "list_transaction_bank_lines", args, &first)
	require.Len(t, first.Page.Lines, 1)
	require.NotNil(t, first.Page.Next)
	args["cursor"] = *first.Page.Next
	declared.succeed(t, "list_transaction_bank_lines", args, &last)
	require.Len(t, last.Page.Lines, 1)
	require.Nil(t, last.Page.Next)
	require.Len(t, want.Transactions[0].BankLines, 2)
	require.Equal(t, want.Transactions[0].BankLines[0].ID, first.Page.Lines[0].ID)
	require.Equal(t, want.Transactions[0].BankLines[1].ID, last.Page.Lines[0].ID)
}

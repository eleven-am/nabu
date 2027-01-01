package mcpapi

import (
	"context"
	"encoding/base64"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	defaultTransactionLimit = 50
	maxTransactionLimit     = 200
)

// bankLineView is one bank-reported line that a transaction is made of.
type bankLineView struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	Date        string `json:"date"`
	Amount      string `json:"amount"`
	Currency    string `json:"currency"`
	Direction   string `json:"direction"`
	Remittance  string `json:"remittance_information"`
}

// recurringLinkView names the recurring charge a transaction belongs to.
type recurringLinkView struct {
	ID        string `json:"id" jsonschema:"id of the recurring charge, as in recurring_charges"`
	Name      string `json:"name"`
	Frequency string `json:"frequency"`
}

// transactionView is a transaction (an event) with its payee, category, optional
// recurring charge and the bank lines it consists of.
type transactionView struct {
	EventID            string             `json:"event_id" jsonschema:"the transaction's id"`
	AccountID          string             `json:"account_id"`
	AccountName        string             `json:"account_name"`
	Date               string             `json:"date"`
	Kind               string             `json:"kind"`
	MoveKind           string             `json:"move_kind"`
	Amount             string             `json:"amount"`
	Currency           string             `json:"currency"`
	Direction          string             `json:"direction"`
	CounterAccountID   string             `json:"counter_account_id,omitempty" jsonschema:"for a move, the account on the other side"`
	CounterAccountName string             `json:"counter_account_name,omitempty" jsonschema:"for a move, the name of the account on the other side"`
	CounterLabel       string             `json:"counter_label,omitempty"`
	CounterAmount      string             `json:"counter_amount,omitempty"`
	CounterCurrency    string             `json:"counter_currency,omitempty"`
	PayeeKey           string             `json:"payee_key"`
	PayeeName          string             `json:"payee_name"`
	CategoryID         string             `json:"category_id,omitempty"`
	Category           string             `json:"category,omitempty"`
	CategoryReason     string             `json:"category_reason"`
	Doubt              string             `json:"doubt"`
	Description        string             `json:"description"`
	Recurring          *recurringLinkView `json:"recurring,omitempty" jsonschema:"the recurring charge this payment belongs to, when it is one"`
	BankLines          []bankLineView     `json:"bank_lines" jsonschema:"the bank lines this transaction is made of; a move between your own accounts has two"`
}

// listTransactionsInput holds the date range, optional filters and paging of list_transactions.
type listTransactionsInput struct {
	AccountID string `json:"account_id,omitempty" jsonschema:"only transactions with a bank line on this account"`
	From      string `json:"from" jsonschema:"first day, YYYY-MM-DD"`
	To        string `json:"to" jsonschema:"last day, YYYY-MM-DD; at most 366 days after from"`
	Direction string `json:"direction,omitempty" jsonschema:"CRDT for money in, DBIT for money out; moves between your own accounts are left out unless account_id is given"`
	MinAmount string `json:"min_amount,omitempty" jsonschema:"smallest amount as a decimal such as 12.50"`
	MaxAmount string `json:"max_amount,omitempty" jsonschema:"largest amount as a decimal such as 99.99"`
	Payee     string `json:"payee,omitempty" jsonschema:"only transactions with this payee, by its name or payee key"`
	Category  string `json:"category_id,omitempty" jsonschema:"only transactions in this category, by id from list_categories"`
	Limit     int    `json:"limit,omitempty" jsonschema:"page size, default 50, at most 200"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"next_cursor of the previous page"`
}

type listTransactionsOutput struct {
	Transactions []transactionView `json:"transactions"`
	NextCursor   string            `json:"next_cursor,omitempty"`
}

// transactionQuery is a validated list_transactions request: the store filter,
// the page size and the decoded paging state.
type transactionQuery struct {
	filter golem.Predicate[store.Event]
	limit  int
	state  []byte
}

// addTransactionTools registers the read-only tool list_transactions.
func (s *server) addTransactionTools() {
	register(s, toolSpec{name: "list_transactions", description: "List transactions in a date range, newest first: each payment, income, refund or move between your own accounts appears once. Each transaction carries its bank lines; a move between your own accounts has two, one on each account, and names the account on the other side. Each transaction and bank line names its account, and a payment of a recurring charge names that charge. event_id is the transaction's id, used by assign_category, reset_category and mark_recurring. Optional account, direction, amount, payee and category filters and cursor paging."}, listTransactions)
}

// listTransactions is the list_transactions tool (read-only). It returns one page
// of transactions in the date range, newest first, with an opaque cursor for the
// next page.
func listTransactions(ctx context.Context, caller *store.Caller[store.Principal], input listTransactionsInput) (listTransactionsOutput, error) {
	query, err := buildTransactionQuery(ctx, caller, input)
	if err != nil {
		return listTransactionsOutput{}, err
	}
	rows, next, err := store.TransactionFeedPage(ctx, caller, query.filter, query.state, query.limit)
	if err != nil {
		return listTransactionsOutput{}, err
	}
	views, err := eventViews(ctx, caller, rows)
	if err != nil {
		return listTransactionsOutput{}, err
	}
	return listTransactionsOutput{Transactions: views, NextCursor: base64.RawURLEncoding.EncodeToString(next)}, nil
}

// buildTransactionQuery validates the input (date range of at most 366 days,
// page size, filters, cursor) and builds the store filter and paging state.
func buildTransactionQuery(ctx context.Context, caller *store.Caller[store.Principal], input listTransactionsInput) (transactionQuery, error) {
	const tool = "list_transactions"
	days, err := parseBoundedDayRange(tool, input.From, input.To)
	if err != nil {
		return transactionQuery{}, err
	}
	limit, err := boundedLimit(tool, input.Limit, defaultTransactionLimit, maxTransactionLimit)
	if err != nil {
		return transactionQuery{}, err
	}
	args, err := feedArgs(tool, input, days)
	if err != nil {
		return transactionQuery{}, err
	}
	filter, err := store.TransactionFeedFilter(ctx, caller, args)
	if err != nil {
		return transactionQuery{}, err
	}
	state, err := base64.RawURLEncoding.DecodeString(input.Cursor)
	if err != nil {
		return transactionQuery{}, invalidInput(tool, "cursor", "cursor must be the next_cursor of a previous page")
	}
	return transactionQuery{filter: filter, limit: limit, state: state}, nil
}

// feedArgs converts the optional filter inputs into store feed arguments,
// setting only those the client supplied.
func feedArgs(tool string, input listTransactionsInput, days dayRange) (store.TransactionFeedArgs, error) {
	args := store.TransactionFeedArgs{From: golem.InputValueOf(days.from), To: golem.InputValueOf(days.to)}
	if input.AccountID != "" {
		accountID, err := parseID(tool, "account_id", input.AccountID)
		if err != nil {
			return args, err
		}
		args.Account = golem.InputValueOf(accountID)
	}
	if input.Direction != "" {
		direction, err := parseDirection(tool, input.Direction)
		if err != nil {
			return args, err
		}
		args.Direction = golem.InputValueOf(direction)
	}
	if input.MinAmount != "" {
		minimum, err := parseAmount(tool, "min_amount", input.MinAmount)
		if err != nil {
			return args, err
		}
		args.Min = golem.InputValueOf(minimum)
	}
	if input.MaxAmount != "" {
		maximum, err := parseAmount(tool, "max_amount", input.MaxAmount)
		if err != nil {
			return args, err
		}
		args.Max = golem.InputValueOf(maximum)
	}
	if input.Category != "" {
		categoryID, err := parseID(tool, "category_id", input.Category)
		if err != nil {
			return args, err
		}
		args.Category = golem.InputValueOf(categoryID.String())
	}
	if input.Payee != "" {
		args.Payee = golem.InputValueOf(input.Payee)
	}
	return args, nil
}

// parseDirection accepts CRDT or DBIT.
func parseDirection(tool, value string) (store.Direction, error) {
	switch direction := store.Direction(value); direction {
	case store.DirectionCredit, store.DirectionDebit:
		return direction, nil
	}
	return "", invalidInput(tool, "direction", "direction must be CRDT or DBIT")
}

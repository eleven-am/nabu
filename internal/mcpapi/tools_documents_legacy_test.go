package mcpapi

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/pdfdocs"
	"github.com/eleven-am/nabu/internal/store"
)

// documentURIPrefix starts the URI given to each generated document resource.
const documentURIPrefix = "nabu://documents/"

// documentOutput describes a generated document; the content itself travels as an
// embedded resource.
type documentOutput struct {
	Filename  string `json:"filename"`
	MIMEType  string `json:"mime_type"`
	SizeBytes int    `json:"size_bytes"`
}

// getStatementInput selects the period, and optionally one account, of a statement.
type getStatementInput struct {
	From      string `json:"from" jsonschema:"first day of the statement, YYYY-MM-DD"`
	To        string `json:"to" jsonschema:"last day of the statement, YYYY-MM-DD; at most 366 days after from"`
	AccountID string `json:"account_id,omitempty" jsonschema:"one account's statement with its bank balances, by its id from list_accounts; omit for the statement of all accounts"`
}

type getReceiptInput struct {
	EventID string `json:"event_id" jsonschema:"the event_id of a transaction, from list_transactions"`
}

type getTabPDFInput struct {
	TabID string `json:"tab_id" jsonschema:"id of the tab, from list_tabs"`
}

// registerDocument registers a tool that builds a PDF and returns it as an
// embedded application/pdf resource, with its name and size as structured output.
func registerDocument[In any](s *server, spec toolSpec, build operation[In, pdfdocs.File]) {
	addTool(s, spec, func(ctx context.Context, caller *store.Caller[store.Principal], input In) (*mcp.CallToolResult, documentOutput, error) {
		file, err := build(ctx, caller, input)
		if err != nil {
			return nil, documentOutput{}, err
		}
		resource := &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: documentURIPrefix + file.Name, MIMEType: pdfdocs.ContentType, Blob: file.Content}}
		return &mcp.CallToolResult{Content: []mcp.Content{resource}}, documentOutput{Filename: file.Name, MIMEType: pdfdocs.ContentType, SizeBytes: len(file.Content)}, nil
	})
}

// addDocumentTools registers the read-only PDF tools get_statement, get_receipt and get_tab_pdf.
func (s *server) addDocumentTools() {
	registerDocument(s, toolSpec{name: "get_statement", description: "A PDF statement for a period, returned as an embedded application/pdf resource. With account_id it is that account's statement, running from the bank's opening balance through every booked line to its closing balance; without it, the statement of all accounts, where moves between your own accounts are listed but not counted as money in or out."}, getStatement)
	registerDocument(s, toolSpec{name: "get_receipt", description: "A PDF receipt for one transaction, returned as an embedded application/pdf resource: amount, payee, dates, account, method, category and the bank's own description."}, getReceipt)
	registerDocument(s, toolSpec{name: "get_tab_pdf", description: "A PDF of a tab, returned as an embedded application/pdf resource: its transactions in date order with what was spent and received. A tab without transactions has nothing to print."}, getTabPDF)
}

// getStatement is the get_statement tool (read-only): the statement of one
// account, or of all accounts when account_id is omitted, for the given days.
func getStatement(ctx context.Context, caller *store.Caller[store.Principal], input getStatementInput) (pdfdocs.File, error) {
	from, err := parseDay("get_statement", "from", input.From)
	if err != nil {
		return pdfdocs.File{}, err
	}
	to, err := parseDay("get_statement", "to", input.To)
	if err != nil {
		return pdfdocs.File{}, err
	}
	if input.AccountID == "" {
		return pdfdocs.AllAccountsStatement(ctx, caller, from, to)
	}
	accountID, err := parseID("get_statement", "account_id", input.AccountID)
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.AccountStatement(ctx, caller, accountID, from, to)
}

// getReceipt is the get_receipt tool (read-only): the receipt of one transaction.
func getReceipt(ctx context.Context, caller *store.Caller[store.Principal], input getReceiptInput) (pdfdocs.File, error) {
	eventID, err := parseID("get_receipt", "event_id", input.EventID)
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.Receipt(ctx, caller, eventID)
}

// getTabPDF is the get_tab_pdf tool (read-only): the PDF of one tab.
func getTabPDF(ctx context.Context, caller *store.Caller[store.Principal], input getTabPDFInput) (pdfdocs.File, error) {
	tabID, err := parseID("get_tab_pdf", "tab_id", input.TabID)
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.Tab(ctx, caller, tabID)
}

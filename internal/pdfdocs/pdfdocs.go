package pdfdocs

import (
	"context"
	"github.com/eleven-am/nabu/internal/banking"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	ContentType = "application/pdf"

	filenamePrefix = "nabu-"
	filenameSuffix = ".pdf"
)

var (
	refuseStatementWithoutAccounts = nothingToPrint("allAccountsStatement", "no bank account is connected yet")
	refuseEmptyTab                 = nothingToPrint("tabStatement", "the tab has no transactions to print yet")
)

func nothingToPrint(operation, message string) error {
	return golem.InputError("NOTHING_TO_PRINT", operation, "", message, nil)
}

type File struct {
	Name    string
	Content []byte
}

func Receipt(ctx context.Context, caller *store.Caller[store.Principal], eventID golem.UUID) (File, error) {
	view, err := store.Receipt(ctx, caller, eventID)
	if err != nil {
		return File{}, err
	}
	receipt, err := receiptOf(view)
	if err != nil {
		return File{}, err
	}
	content, err := documents.RenderReceipt(receipt)
	return File{Name: filename("receipt", receiptSubject(view), receiptDay(view).String(), banking.AmountRat(view.Row.Amount).FloatString(2), view.Row.EventID.String()[:4]), Content: content}, err
}

func AccountStatement(ctx context.Context, caller *store.Caller[store.Principal], accountID golem.UUID, from, to golem.Date) (File, error) {
	view, err := store.AccountStatement(ctx, caller, accountID, from, to)
	if err != nil {
		return File{}, err
	}
	statement, err := accountStatementOf(view)
	if err != nil {
		return File{}, err
	}
	content, err := documents.RenderAccountStatement(statement)
	return File{Name: filename("statement", view.Account.Name, periodInFilename(from, to)), Content: content}, err
}

func AllAccountsStatement(ctx context.Context, caller *store.Caller[store.Principal], from, to golem.Date) (File, error) {
	view, err := store.AllAccountsStatement(ctx, caller, from, to)
	if err != nil {
		return File{}, err
	}
	if len(view.Banks) == 0 {
		return File{}, refuseStatementWithoutAccounts
	}
	statement, err := allAccountsStatementOf(view)
	if err != nil {
		return File{}, err
	}
	content, err := documents.RenderAllAccountsStatement(statement)
	return File{Name: filename("statement", "all accounts", periodInFilename(from, to)), Content: content}, err
}

func Tab(ctx context.Context, caller *store.Caller[store.Principal], tabID golem.UUID) (File, error) {
	view, err := store.TabStatement(ctx, caller, tabID)
	if err != nil {
		return File{}, err
	}
	if len(view.Rows) == 0 {
		return File{}, refuseEmptyTab
	}
	tab, err := tabOf(view)
	if err != nil {
		return File{}, err
	}
	content, err := documents.RenderTab(tab)
	return File{Name: filename("tab", view.Tab.Name), Content: content}, err
}

func receiptDay(view store.ReceiptView) golem.Date {
	if view.PaidOn.Valid {
		return view.PaidOn.Value
	}
	return view.Row.Date
}

func receiptSubject(view store.ReceiptView) string {
	if view.Row.BetweenAccounts() {
		return "transfer"
	}
	return view.Row.Payee
}

func filename(kind string, parts ...string) string {
	name := filenamePrefix + kind
	for _, part := range parts {
		if slug := slugOf(part); slug != "" {
			name += "-" + slug
		}
	}
	return name + filenameSuffix
}

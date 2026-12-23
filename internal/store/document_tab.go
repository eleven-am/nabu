package store

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const tabStatementOperation = "tabStatement"

var refuseUnknownTab = refusal{"UNKNOWN_TAB", tabStatementOperation, "tabId", "the tab does not exist"}.err

// TabStatementView is the statement of a tab: the tab, the viewer's current day,
// the banks involved and the transactions in the tab ordered by day.
type TabStatementView struct {
	Tab         TabView
	GeneratedOn golem.Date
	Banks       []string
	Rows        []DocumentRow
}

// TabStatement builds the statement of one of the caller's tabs. It reads only
// what the caller owns and writes nothing. It refuses with UNKNOWN_TAB when the
// caller has no such tab.
func TabStatement(ctx context.Context, caller *Caller[Principal], tabID golem.UUID) (TabStatementView, error) {
	tab, err := ViewTab(ctx, caller, TabArgs{ID: tabID})
	if err != nil {
		return TabStatementView{}, err
	}
	if tab == nil {
		return TabStatementView{}, refuseUnknownTab(nil)
	}
	view := TabStatementView{Tab: *tab}
	if view.GeneratedOn, err = viewerToday(ctx); err != nil {
		return TabStatementView{}, err
	}
	events, err := ownDocumentEvents(ctx, caller, EventsInTab(tabID))
	if err != nil {
		return TabStatementView{}, err
	}
	slices.SortFunc(events, func(a, b documentEvent) int {
		return cmp.Or(compareDays(a.date, b.date), strings.Compare(a.id.String(), b.id.String()))
	})
	if view.Rows, err = documentRowsOf(ctx, caller, events); err != nil {
		return TabStatementView{}, err
	}
	view.Banks = banksOfRows(view.Rows)
	return view, nil
}

// daysSpanned counts the days from first to last, both included.
func daysSpanned(first, last golem.Date) int32 {
	start := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, time.UTC)
	return int32(end.Sub(start).Hours()/24) + 1
}

// banksOfRows lists the distinct banks of the rows in order of first appearance.
func banksOfRows(rows []DocumentRow) []string {
	var banks []string
	for _, row := range rows {
		if !slices.Contains(banks, row.Bank) {
			banks = append(banks, row.Bank)
		}
	}
	return banks
}

// RefusedAsUnknownDocumentSubject reports whether err is a bad-input refusal of
// the statement, receipt or tab statement operations whose reason starts with
// UNKNOWN_, meaning the document's subject does not exist for the caller.
func RefusedAsUnknownDocumentSubject(err error) bool {
	var public *golem.Error
	if !errors.As(err, &public) || public.Code != golem.CodeBadUserInput {
		return false
	}
	switch public.Operation {
	case statementOperation, receiptOperation, tabStatementOperation:
		return strings.HasPrefix(string(public.Reason), "UNKNOWN_")
	default:
		return false
	}
}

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

type TabStatementView struct {
	Tab         TabView
	GeneratedOn golem.Date
	Banks       []string
	Rows        []DocumentRow
}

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

func daysSpanned(first, last golem.Date) int32 {
	start := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, time.UTC)
	return int32(end.Sub(start).Hours()/24) + 1
}

func banksOfRows(rows []DocumentRow) []string {
	var banks []string
	for _, row := range rows {
		if !slices.Contains(banks, row.Bank) {
			banks = append(banks, row.Bank)
		}
	}
	return banks
}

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

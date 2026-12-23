package pdfdocs

import (
	"fmt"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/store"
)

// tabOf lays out a tab as a document: its period and details, a summary of spent and
// received per currency with transaction and day counts, and one entry per
// transaction. It returns the first money-formatting error.
func tabOf(view store.TabStatementView) (documents.Tab, error) {
	m := newPrintContext()
	tab := documents.Tab{
		Generated: generatedOn(view.GeneratedOn, view.Banks),
		Name:      view.Tab.Name,
		Period:    "No transactions yet",
	}
	var note string
	if view.Tab.Note != nil {
		note = *view.Tab.Note
	}
	tab.Details = presentOnly(note)
	if view.Tab.First != nil && view.Tab.Last != nil {
		tab.Period = periodOf(*view.Tab.First, *view.Tab.Last)
		tab.Details = presentOnly(countOf(int(view.Tab.Count), "transaction"), note)
	}
	labelled := len(view.Tab.Totals) > 1
	var spent, received []string
	for _, total := range view.Tab.Totals {
		tab.Summary = append(tab.Summary, spentFigureOf(m, total, labelled), receivedFigureOf(m, total, labelled))
		spent = append(spent, totalOf(m, total.Spent, total.Currency, labelled))
		received = append(received, totalOf(m, total.Received, total.Currency, labelled))
	}
	tab.Summary = append(tab.Summary,
		documents.Figure{Label: "Transactions", Value: fmt.Sprint(view.Tab.Count)},
		documents.Figure{Label: "Days", Value: fmt.Sprint(view.Tab.Days)},
	)
	tab.Total = documents.Totals{Out: strings.Join(presentOnly(spent...), " · "), In: strings.Join(presentOnly(received...), " · ")}
	mainCurrency := mainCurrencyOf(view.Rows)
	tab.Entries = make([]documents.Entry, len(view.Rows))
	for i, row := range view.Rows {
		tab.Entries[i] = everyAccountEntryOf(m, row, mainCurrency)
	}
	return tab, m.money.err
}

func spentFigureOf(m *printContext, total store.TabTotal, labelled bool) documents.Figure {
	label := inCurrency("Spent", total.Currency, labelled)
	if isZero(total.Spent) {
		return documents.Figure{Label: label, Value: m.money.figure(total.Spent, total.Currency, ""), Tone: documents.Muted}
	}
	return documents.Figure{Label: label, Value: m.money.figure(total.Spent, total.Currency, debitSign)}
}

func receivedFigureOf(m *printContext, total store.TabTotal, labelled bool) documents.Figure {
	label := inCurrency("Received", total.Currency, labelled)
	if isZero(total.Received) {
		return documents.Figure{Label: label, Value: m.money.figure(total.Received, total.Currency, ""), Tone: documents.Muted}
	}
	return documents.Figure{Label: label, Value: m.money.figure(total.Received, total.Currency, creditSign), Tone: documents.Incoming}
}

func totalOf(m *printContext, amount golem.Decimal, currency string, labelled bool) string {
	switch {
	case isZero(amount):
		return ""
	case labelled:
		return m.money.figure(amount, currency, "")
	default:
		return m.money.bare(amount, currency)
	}
}

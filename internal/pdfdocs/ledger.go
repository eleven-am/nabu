package pdfdocs

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	unknownAccountName  = "Another account"
	betweenAccounts     = "Between your accounts"
	uncountedMoveDetail = betweenAccounts + " · not counted"
	unreportedBalance   = "Not reported"
	missingBalance      = "—"
)

var moveKindWords = map[store.MoveKind]string{
	store.MoveTopUp:         "top-up",
	store.MoveCardBill:      "card bill",
	store.MoveExchange:      "exchange",
	store.MoveReturnedDebit: "returned debit",
}

var methodWords = map[ledger.Method]string{
	ledger.CardMethod:        "card",
	ledger.DirectDebitMethod: "direct debit",
	ledger.TransferMethod:    "transfer",
}

// printContext carries what one document being laid out shares: its money formatter,
// which remembers the first formatting error, and its logo cache.
type printContext struct {
	money moneyFormat
	logos logoPrints
}

func newPrintContext() *printContext {
	return &printContext{logos: logoPrints{}}
}

func moveName(move *store.DocumentMove) string {
	return cmp.Or(move.From, unknownAccountName) + " → " + cmp.Or(move.To, unknownAccountName)
}

func everyAccountEntryOf(m *printContext, row store.DocumentRow, mainCurrency string) documents.Entry {
	entry := documents.Entry{Date: shortDay(row.Date), Name: row.Payee, Logo: m.logos.of(row.Logo)}
	if row.BetweenAccounts() {
		entry.Name, entry.Detail, entry.Uncounted = moveName(row.Move), uncountedMoveDetail, true
	} else {
		entry.Detail = everyAccountDetail(m, row)
	}
	amount := m.money.bare(row.Amount, row.Currency)
	if row.Currency != mainCurrency {
		amount = m.money.figure(row.Amount, row.Currency, "")
	}
	if row.Direction == store.DirectionCredit {
		entry.In = amount
	} else {
		entry.Out = amount
	}
	return entry
}

func everyAccountDetail(m *printContext, row store.DocumentRow) string {
	var parts []string
	if label := categoryOrMethod(row); label != "" {
		parts = append(parts, label)
	}
	parts = append(parts, row.Account)
	if row.Original != nil {
		parts = append(parts, m.money.figure(row.Original.Amount, row.Original.Currency, ""))
	}
	return strings.Join(parts, " · ")
}

func categoryOrMethod(row store.DocumentRow) string {
	if row.Category != nil {
		return row.Category.Name
	}
	if row.Method == ledger.CardMethod {
		return ""
	}
	return capitalised(methodWords[row.Method])
}

// mainCurrencyOf returns the currency used by most rows, the lexically first among
// equals. It is empty when there are no rows.
func mainCurrencyOf(rows []store.DocumentRow) string {
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Currency]++
	}
	main := ""
	for _, currency := range slices.Sorted(maps.Keys(counts)) {
		if counts[currency] > counts[main] {
			main = currency
		}
	}
	return main
}

// accountStatementOf lays out one account's statement: balances, money in and out, one
// line per transaction, and, when the bank's balances do not agree with the
// transactions, a note stating the difference. It returns the first money-formatting
// error.
func accountStatementOf(view store.AccountStatementView) (documents.AccountStatement, error) {
	m := newPrintContext()
	currency := view.Account.Currency
	statement := documents.AccountStatement{
		Generated: generatedOn(view.GeneratedOn, []string{view.Account.Bank}),
		Account:   view.Account.Name,
		Period:    periodOf(view.From, view.To),
		Details:   presentOnly(view.Account.Holder, view.Account.IBAN),
		Opening:   balanceOf(m, view.Opening, currency),
		Closing:   balanceOf(m, view.Closing, currency),
	}
	statement.Summary = []documents.Figure{
		balanceFigureOf(m, "Opening balance", view.Opening, currency),
		{Label: "Money in", Value: m.money.figure(view.In, currency, creditSign), Tone: documents.Incoming},
		{Label: "Money out", Value: m.money.figure(view.Out, currency, debitSign)},
		balanceFigureOf(m, "Closing balance", view.Closing, currency),
	}
	statement.Lines = make([]documents.BalancedEntry, len(view.Lines))
	for i, line := range view.Lines {
		statement.Lines[i] = statementLineOf(m, line, currency)
	}
	if view.Difference.Valid {
		statement.Discrepancy = []documents.Span{
			{Text: "Difference of " + m.money.signedFigure(view.Difference.Value, currency), Strong: true},
			{Text: " between the transactions and the bank's balance. nabu shows every line exactly as the bank reported it and states the bank's own opening and closing balances."},
		}
	}
	return statement, m.money.err
}

func balanceOf(m *printContext, balance *store.StatementBalance, currency string) documents.Balance {
	if balance == nil {
		return documents.Balance{Amount: missingBalance}
	}
	return documents.Balance{Date: shortDay(balance.On), Amount: m.money.signedBare(balance.Amount, currency)}
}

func balanceFigureOf(m *printContext, label string, balance *store.StatementBalance, currency string) documents.Figure {
	if balance == nil {
		return documents.Figure{Label: label, Value: unreportedBalance, Tone: documents.Muted}
	}
	return documents.Figure{Label: label + ", " + shortDay(balance.On), Value: m.money.signedFigure(balance.Amount, currency)}
}

func statementLineOf(m *printContext, line store.StatementLine, currency string) documents.BalancedEntry {
	first := line.Rows[0]
	entry := documents.Entry{Date: shortDay(line.Date), Name: strings.Join(line.Payees, ", "), Detail: oneAccountDetail(m, line)}
	if first.BetweenAccounts() {
		entry.Name = ownSideMoveName(first)
	}
	for _, row := range line.Rows {
		if logo := m.logos.of(row.Logo); logo != nil {
			entry.Logo = logo
			break
		}
	}
	amount := m.money.bare(line.Amount, currency)
	if line.Direction == store.DirectionCredit {
		entry.In = amount
	} else {
		entry.Out = amount
	}
	shown := documents.BalancedEntry{Entry: entry}
	if line.Balance.Valid {
		shown.Balance = m.money.signedBare(line.Balance.Value, currency)
	}
	return shown
}

func ownSideMoveName(row store.DocumentRow) string {
	if row.Direction == store.DirectionCredit {
		return "From " + cmp.Or(row.Move.From, unknownAccountName)
	}
	return "To " + cmp.Or(row.Move.To, unknownAccountName)
}

func oneAccountDetail(m *printContext, line store.StatementLine) string {
	first := line.Rows[0]
	if first.BetweenAccounts() {
		return strings.Join(presentOnly(betweenAccounts, moveKindWords[first.MoveKind]), " · ")
	}
	var parts []string
	if category := sharedCategory(line.Rows); category != "" {
		parts = append(parts, category)
	}
	if method := methodWords[first.Method]; method != "" {
		parts = append(parts, method)
	}
	if line.Grouped() {
		parts = append(parts, fmt.Sprintf("%d payments", len(line.Rows)))
	} else if first.Original != nil {
		parts = append(parts, m.money.figure(first.Original.Amount, first.Original.Currency, ""))
	}
	return capitalised(strings.Join(parts, " · "))
}

func sharedCategory(rows []store.DocumentRow) string {
	if rows[0].Category == nil {
		return ""
	}
	for _, row := range rows[1:] {
		if row.Category == nil || row.Category.Name != rows[0].Category.Name {
			return ""
		}
	}
	return rows[0].Category.Name
}

// allAccountsStatementOf lays out the statement covering every connected account:
// money in, money out, net and between-accounts totals per currency, and one entry per
// transaction. It returns the first money-formatting error.
func allAccountsStatementOf(view store.AllAccountsStatementView) (documents.AllAccountsStatement, error) {
	m := newPrintContext()
	statement := documents.AllAccountsStatement{
		Generated: generatedOn(view.GeneratedOn, view.Banks),
		Period:    periodOf(view.From, view.To),
		Details:   presentOnly(view.Holder, strings.Join(view.Banks, ", ")),
	}
	labelled := len(view.Totals) > 1
	for _, totals := range view.Totals {
		statement.Summary = append(statement.Summary,
			documents.Figure{Label: inCurrency("Money in", totals.Currency, labelled), Value: m.money.figure(totals.In, totals.Currency, creditSign), Tone: documents.Incoming},
			documents.Figure{Label: inCurrency("Money out", totals.Currency, labelled), Value: m.money.figure(totals.Out, totals.Currency, debitSign)},
			documents.Figure{Label: inCurrency("Net", totals.Currency, labelled), Value: m.money.signedFigure(totals.Net, totals.Currency)},
			documents.Figure{Label: inCurrency("Between accounts", totals.Currency, labelled), Value: m.money.figure(totals.BetweenAccounts, totals.Currency, ""), Tone: documents.Muted},
		)
	}
	mainCurrency := mainCurrencyOf(view.Rows)
	statement.Entries = make([]documents.Entry, len(view.Rows))
	for i, row := range view.Rows {
		statement.Entries[i] = everyAccountEntryOf(m, row, mainCurrency)
	}
	return statement, m.money.err
}

// inCurrency appends the currency to label when the document shows several currencies
// and must tell them apart.
func inCurrency(label, currency string, labelled bool) string {
	if !labelled {
		return label
	}
	return label + " · " + currency
}

func countOf(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// presentOnly returns the values that are not blank, in order.
func presentOnly(values ...string) []string {
	var present []string
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			present = append(present, value)
		}
	}
	return present
}

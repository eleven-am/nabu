package pdfdocs

import (
	"bytes"
	"image"
	stdcolor "image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
)

func date(t *testing.T, text string) golem.Date {
	t.Helper()
	day, err := golem.ParseDate(text)
	require.NoError(t, err)
	return day
}

func decimal(t *testing.T, text string) golem.Decimal {
	t.Helper()
	amount, err := golem.ParseDecimal(text)
	require.NoError(t, err)
	return amount
}

func transparentPNG(t *testing.T) []byte {
	t.Helper()
	canvas := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	canvas.Set(2, 2, stdcolor.NRGBA{R: 200, A: 255})
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, canvas))
	return encoded.Bytes()
}

func edfRow(t *testing.T) store.DocumentRow {
	return store.DocumentRow{
		EventID:   golem.UUID{1},
		Date:      date(t, "2026-11-03"),
		Payee:     "EDF",
		Category:  &store.DocumentCategory{Name: "Utilities", Color: store.ColorSlate},
		Account:   "Boursorama Banque",
		Bank:      "Boursorama Banque",
		Kind:      store.EventPurchase,
		Method:    ledger.DirectDebitMethod,
		Amount:    decimal(t, "1148.5"),
		Direction: store.DirectionDebit,
		Currency:  "EUR",
	}
}

func factValue(facts []documents.Fact, label string) (documents.Fact, bool) {
	for _, fact := range facts {
		if fact.Label == label {
			return fact, true
		}
	}
	return documents.Fact{}, false
}

func TestAReceiptFormatsItsAmountDatesCategoryAndBankText(t *testing.T) {
	row := edfRow(t)
	view := store.ReceiptView{
		Row:         row,
		GeneratedOn: date(t, "2026-12-12"),
		Account:     store.ReceiptAccount{Name: "Boursorama Banque", IBAN: "FR76 0000"},
		Holder:      "Ana Lima",
		Banks:       []string{"Boursorama Banque"},
		Mandate:     "MM42",
		Description: []string{"PRLV SEPA EDF", "CLIENT 42"},
		Recurring:   &store.ReceiptRecurring{Name: "EDF", Frequency: store.RecurringMonthly, FirstSeen: date(t, "2026-03-03")},
	}

	receipt, err := receiptOf(view)
	require.NoError(t, err)

	assert.Equal(t, documents.Generated{Day: "12 December", Date: "12 December 2026", Banks: []string{"Boursorama Banque"}}, receipt.Generated)
	assert.Equal(t, documents.Amount{Sign: "−", Symbol: "€", Whole: "1,148", Fraction: ".50"}, receipt.Amount)
	assert.Equal(t, "EDF", receipt.Title)
	var sentence string
	for _, span := range receipt.Sentence {
		sentence += span.Text
	}
	assert.Equal(t, "Paid by direct debit from Boursorama Banque on Tuesday 3 November 2026. Your monthly EDF payment, tracked since March 2026.", sentence)
	category, _ := factValue(receipt.Facts, "Category")
	assert.Equal(t, documents.Fact{Label: "Category", Value: "Utilities", DotColor: "#4f6d8a"}, category)
	method, _ := factValue(receipt.Facts, "Method")
	assert.Equal(t, "SEPA direct debit · mandate MM42", method.Value)
	description, _ := factValue(receipt.Facts, "Bank's description")
	assert.Equal(t, documents.Fact{Label: "Bank's description", Value: "PRLV SEPA EDF\nCLIENT 42", Mono: true}, description)
	from, _ := factValue(receipt.Facts, "From account")
	assert.Equal(t, "Boursorama Banque · FR76 0000", from.Value)
}

func TestAReceiptCarriesTheLogoAsAJPEGOnlyWhenThePayeeHasOne(t *testing.T) {
	withLogo := edfRow(t)
	withLogo.Logo = &store.LogoContent{Bytes: transparentPNG(t), ContentType: "image/png"}
	unreadable := edfRow(t)
	unreadable.Logo = &store.LogoContent{Bytes: []byte("not an image"), ContentType: "image/png"}

	shown, err := receiptOf(store.ReceiptView{Row: withLogo, GeneratedOn: date(t, "2026-12-12")})
	require.NoError(t, err)
	_, err = jpeg.Decode(bytes.NewReader(shown.Logo))
	assert.NoError(t, err, "the stored PNG is printed as a JPEG")

	for name, row := range map[string]store.DocumentRow{"no logo": edfRow(t), "unreadable logo": unreadable} {
		receipt, err := receiptOf(store.ReceiptView{Row: row, GeneratedOn: date(t, "2026-12-12")})
		require.NoError(t, err)
		assert.Nil(t, receipt.Logo, name)
	}
}

func TestAReceiptOfAForeignPaymentShowsTheOriginalAmount(t *testing.T) {
	row := edfRow(t)
	row.Method = ledger.CardMethod
	row.Original = &store.DocumentMoney{Amount: decimal(t, "49.4"), Currency: "GBP"}

	receipt, err := receiptOf(store.ReceiptView{Row: row, GeneratedOn: date(t, "2026-12-12"), CardTail: "0293", CardLabel: "Visa Ultim", Account: store.ReceiptAccount{Name: "Boursorama Banque"}})
	require.NoError(t, err)

	original, _ := factValue(receipt.Facts, "Original amount")
	assert.Equal(t, "£49.40", original.Value)
	card, _ := factValue(receipt.Facts, "Card")
	assert.Equal(t, "Visa Ultim · ·· 0293 · Boursorama Banque", card.Value)
}

func TestAReceiptOfAMoveNamesBothAccountsWithoutASign(t *testing.T) {
	row := edfRow(t)
	row.Kind, row.Category, row.Method = store.EventMove, nil, ledger.TransferMethod
	row.Move = &store.DocumentMove{From: "Boursorama Banque", To: "Revolut EUR", OtherSideConnected: true}
	view := store.ReceiptView{Row: row, GeneratedOn: date(t, "2026-12-12"), Holder: "Ana Lima", Account: store.ReceiptAccount{Name: "Boursorama Banque"},
		Counter: &store.ReceiptCounter{ReceiptAccount: store.ReceiptAccount{Name: "Revolut EUR", IBAN: "FR76 1111"}, BookedOn: golem.Null[golem.Date]{Value: date(t, "2026-11-04"), Valid: true}}}

	receipt, err := receiptOf(view)
	require.NoError(t, err)

	assert.Equal(t, "Transfer between your accounts", receipt.Eyebrow)
	assert.Equal(t, "Boursorama Banque → Revolut EUR", receipt.Title)
	assert.Empty(t, receipt.Amount.Sign)
	to, _ := factValue(receipt.Facts, "To")
	assert.Equal(t, "Revolut EUR · FR76 1111", to.Value)
	arrived, _ := factValue(receipt.Facts, "Arrived at Revolut EUR")
	assert.Equal(t, "Wednesday 4 November 2026", arrived.Value)
	holder, _ := factValue(receipt.Facts, "Account holder")
	assert.Equal(t, "Ana Lima, both accounts", holder.Value)
}

func TestAnAccountStatementFormatsBalancesGroupsAndTheDifference(t *testing.T) {
	card := edfRow(t)
	card.Method, card.Category, card.Amount = ledger.CardMethod, &store.DocumentCategory{Name: "Dining", Color: store.ColorAmber}, decimal(t, "10")
	view := store.AccountStatementView{
		Account:     store.StatementAccount{Name: "Boursorama Banque", Bank: "Boursorama Banque", IBAN: "FR76 0000", Holder: "Ana Lima", Currency: "EUR"},
		From:        date(t, "2026-11-01"),
		To:          date(t, "2026-11-30"),
		GeneratedOn: date(t, "2026-12-12"),
		Opening:     &store.StatementBalance{Amount: decimal(t, "944.82"), On: date(t, "2026-10-31")},
		Closing:     &store.StatementBalance{Amount: decimal(t, "-390.2"), On: date(t, "2026-11-30")},
		Lines: []store.StatementLine{
			{Date: date(t, "2026-11-02"), Rows: []store.DocumentRow{card, card}, Payees: []string{"Overlook"}, Amount: decimal(t, "20"), Direction: store.DirectionDebit, Balance: golem.Null[golem.Decimal]{Value: decimal(t, "924.82"), Valid: true}},
			{Date: date(t, "2026-11-05"), Rows: []store.DocumentRow{edfRow(t)}, Payees: []string{"EDF"}, Amount: decimal(t, "1315.02"), Direction: store.DirectionDebit, Balance: golem.Null[golem.Decimal]{Value: decimal(t, "-390.2"), Valid: true}},
		},
		In:         decimal(t, "3763.43"),
		Out:        decimal(t, "1335.02"),
		Difference: golem.Null[golem.Decimal]{Value: decimal(t, "200"), Valid: true},
	}

	statement, err := accountStatementOf(view)
	require.NoError(t, err)

	assert.Equal(t, "November 2026", statement.Period)
	assert.Equal(t, []string{"Ana Lima", "FR76 0000"}, statement.Details)
	assert.Equal(t, []documents.Figure{
		{Label: "Opening balance, 31 Oct", Value: "€944.82"},
		{Label: "Money in", Value: "+€3,763.43", Tone: documents.Incoming},
		{Label: "Money out", Value: "−€1,335.02"},
		{Label: "Closing balance, 30 Nov", Value: "−€390.20"},
	}, statement.Summary)
	assert.Equal(t, documents.Balance{Date: "31 Oct", Amount: "944.82"}, statement.Opening)
	assert.Equal(t, "Dining · card · 2 payments", statement.Lines[0].Detail)
	assert.Equal(t, "20.00", statement.Lines[0].Out)
	assert.Equal(t, "Utilities · direct debit", statement.Lines[1].Detail)
	assert.Equal(t, "−390.20", statement.Lines[1].Balance)
	require.NotEmpty(t, statement.Discrepancy)
	assert.Equal(t, documents.Span{Text: "Difference of €200.00", Strong: true}, statement.Discrepancy[0])
}

func TestAnAccountStatementWithoutBankBalancesSaysTheyWereNotReported(t *testing.T) {
	view := store.AccountStatementView{Account: store.StatementAccount{Name: "Fjord", Bank: "Fjord", Currency: "EUR"}, From: date(t, "2026-11-03"), To: date(t, "2026-11-20"), GeneratedOn: date(t, "2026-12-12")}

	statement, err := accountStatementOf(view)
	require.NoError(t, err)

	assert.Equal(t, "3 – 20 November 2026", statement.Period)
	assert.Equal(t, documents.Figure{Label: "Opening balance", Value: "Not reported", Tone: documents.Muted}, statement.Summary[0])
	assert.Equal(t, "—", statement.Opening.Amount)
	assert.Empty(t, statement.Discrepancy)
}

func TestTheAllAccountsStatementGreysMovesAndMarksOtherCurrencies(t *testing.T) {
	move := edfRow(t)
	move.Kind, move.Category, move.Method, move.Move = store.EventMove, nil, ledger.TransferMethod, &store.DocumentMove{From: "Revolut EUR", To: "Revolut EUR savings"}
	dollars := edfRow(t)
	dollars.Currency, dollars.Category, dollars.Method, dollars.Account = "USD", nil, ledger.CardMethod, "Chase card"
	view := store.AllAccountsStatementView{
		From: date(t, "2026-11-01"), To: date(t, "2026-11-30"), GeneratedOn: date(t, "2026-12-12"), Holder: "Ana Lima", Banks: []string{"Boursorama Banque", "Revolut"},
		Rows: []store.DocumentRow{edfRow(t), edfRow(t), move, dollars},
		Totals: []store.CurrencyStatementTotals{
			{Currency: "EUR", In: decimal(t, "0"), Out: decimal(t, "2297"), Net: decimal(t, "-2297"), BetweenAccounts: decimal(t, "1148.5")},
			{Currency: "USD", In: decimal(t, "0"), Out: decimal(t, "1148.5"), Net: decimal(t, "-1148.5"), BetweenAccounts: decimal(t, "0")},
		},
	}

	statement, err := allAccountsStatementOf(view)
	require.NoError(t, err)

	assert.Equal(t, []string{"Ana Lima", "Boursorama Banque, Revolut"}, statement.Details)
	assert.Equal(t, documents.Entry{Date: "3 Nov", Name: "EDF", Detail: "Utilities · Boursorama Banque", Out: "1,148.50"}, statement.Entries[0])
	assert.Equal(t, documents.Entry{Date: "3 Nov", Name: "Revolut EUR → Revolut EUR savings", Detail: "Between your accounts · not counted", Out: "1,148.50", Uncounted: true}, statement.Entries[2])
	assert.Equal(t, documents.Entry{Date: "3 Nov", Name: "EDF", Detail: "Chase card", Out: "$1,148.50"}, statement.Entries[3])
	assert.Equal(t, documents.Figure{Label: "Net · EUR", Value: "−€2,297.00"}, statement.Summary[2])
	assert.Len(t, statement.Summary, 8)
}

func TestATabStatesItsSpanCountNoteAndTotal(t *testing.T) {
	note := "Trip with my best friend"
	first, last := date(t, "2026-11-28"), date(t, "2026-12-03")
	foreign := edfRow(t)
	foreign.Original = &store.DocumentMoney{Amount: decimal(t, "3.1"), Currency: "GBP"}
	foreign.Category, foreign.Method, foreign.Account = &store.DocumentCategory{Name: "Transport", Color: store.ColorSlate}, ledger.CardMethod, "Boursorama Banque card"
	view := store.TabStatementView{
		Tab:         store.TabView{Name: "London & Paris", Note: &note, First: &first, Last: &last, Count: 2, Days: 6, Totals: []store.TabTotal{{Currency: "EUR", Spent: decimal(t, "2297"), Received: decimal(t, "0")}}},
		GeneratedOn: date(t, "2026-12-12"),
		Banks:       []string{"American Express", "Boursorama Banque"},
		Rows:        []store.DocumentRow{edfRow(t), foreign},
	}

	tab, err := tabOf(view)
	require.NoError(t, err)

	assert.Equal(t, "28 November – 3 December 2026", tab.Period)
	assert.Equal(t, []string{"2 transactions", "Trip with my best friend"}, tab.Details)
	assert.Equal(t, []documents.Figure{
		{Label: "Spent", Value: "−€2,297.00"},
		{Label: "Received", Value: "€0.00", Tone: documents.Muted},
		{Label: "Transactions", Value: "2"},
		{Label: "Days", Value: "6"},
	}, tab.Summary)
	assert.Equal(t, documents.Totals{Out: "2,297.00"}, tab.Total)
	assert.Equal(t, "Transport · Boursorama Banque card · £3.10", tab.Entries[1].Detail)
}

func TestAnEmptyTabSaysItHasNoTransactionsYet(t *testing.T) {
	tab, err := tabOf(store.TabStatementView{Tab: store.TabView{Name: "Someday"}, GeneratedOn: date(t, "2026-12-12")})
	require.NoError(t, err)

	assert.Equal(t, "No transactions yet", tab.Period)
	assert.Empty(t, tab.Details)
	assert.Equal(t, documents.Totals{}, tab.Total)
}

func TestPeriodsReadAsAMonthADayOrASpan(t *testing.T) {
	cases := map[[2]string]string{
		{"2026-11-01", "2026-11-30"}: "November 2026",
		{"2026-02-01", "2026-02-28"}: "February 2026",
		{"2026-11-03", "2026-11-03"}: "3 November 2026",
		{"2026-05-01", "2026-05-06"}: "1 – 6 May 2026",
		{"2026-11-28", "2026-12-03"}: "28 November – 3 December 2026",
		{"2026-12-28", "2027-01-03"}: "28 December 2026 – 3 January 2027",
	}
	for span, want := range cases {
		assert.Equal(t, want, periodOf(date(t, span[0]), date(t, span[1])), span)
	}
}

func TestFilenamesNameTheDocumentItsSubjectAndPeriod(t *testing.T) {
	assert.Equal(t, "nabu-statement-boursorama-2026-11.pdf", filename("statement", "Boursorama", periodInFilename(date(t, "2026-11-01"), date(t, "2026-11-30"))))
	assert.Equal(t, "nabu-statement-all-accounts-2026-11-03-to-2026-11-20.pdf", filename("statement", "all accounts", periodInFilename(date(t, "2026-11-03"), date(t, "2026-11-20"))))
	assert.Equal(t, "nabu-receipt-edf-2026-11-03.pdf", filename("receipt", "EDF", "2026-11-03"))
	assert.Equal(t, "nabu-tab-london-paris.pdf", filename("tab", "London & Paris"))
	assert.Equal(t, "nabu-tab-amelie-noelle.pdf", filename("tab", "Amélie  Noëlle!"))
	assert.Equal(t, "nabu-tab.pdf", filename("tab", "✈️"))
}

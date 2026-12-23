package store_test

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func day(t *testing.T, text string) golem.Date {
	t.Helper()
	date, err := golem.ParseDate(text)
	require.NoError(t, err)
	return date
}

func (f ledgerFixture) bankBalance(t *testing.T, account syncAccount, balanceType, asOf, amount string) {
	t.Helper()
	value, err := golem.ParseDecimal(amount)
	require.NoError(t, err)
	_, err = f.env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(f.user.ID), store.Balances.AccountID.Create(account.id), store.Balances.BalanceType.Create(balanceType),
		store.Balances.AsOf.Create(day(t, asOf)), store.Balances.Amount.Create(value), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(f.env.Clock.Now())))
	require.NoError(t, err)
}

func (f ledgerFixture) statement(t *testing.T, account syncAccount, from, to string) store.AccountStatementView {
	t.Helper()
	view, err := store.AccountStatement(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), account.id, day(t, from), day(t, to))
	require.NoError(t, err)
	return view
}

func (f ledgerFixture) receipt(t *testing.T, account syncAccount, entryReference string) store.ReceiptView {
	t.Helper()
	view, err := store.Receipt(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), f.eventOf(t, f.recordID(t, account, entryReference)).id)
	require.NoError(t, err)
	return view
}

func (f ledgerFixture) novemberBalances(t *testing.T, closing string) {
	t.Helper()
	f.bankBalance(t, f.current, "CLBD", "2026-10-15", "500.00")
	f.bankBalance(t, f.current, "CLBD", "2026-10-31", "1000.00")
	f.bankBalance(t, f.current, "CLBD", "2026-11-30", closing)
	f.bankBalance(t, f.current, "CLBD", "2026-12-05", "9999.00")
}

func decimalText(t *testing.T, value golem.Decimal) string {
	t.Helper()
	exact, ok := new(big.Rat).SetString(value.String())
	require.True(t, ok)
	text := exact.FloatString(int(value.Scale()))
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

func TestAnAccountStatementRunsFromTheBanksOpeningBalanceThroughEveryLineToItsClosing(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	fixture.novemberBalances(t, "3700.00")

	view := fixture.statement(t, fixture.current, "2026-11-01", "2026-11-30")

	require.NotNil(t, view.Opening)
	require.NotNil(t, view.Closing)
	assert.Equal(t, "2026-10-31", view.Opening.On.String(), "the latest bank balance before the period")
	assert.Equal(t, "1000", decimalText(t, view.Opening.Amount))
	assert.Equal(t, "2026-11-30", view.Closing.On.String(), "the latest bank balance within the period")
	assert.Equal(t, "3700", decimalText(t, view.Closing.Amount))
	assert.Equal(t, "3040", decimalText(t, view.In))
	assert.Equal(t, "340", decimalText(t, view.Out), "the move to savings leaves this account")
	var dates, balances []string
	for _, line := range view.Lines {
		dates = append(dates, line.Date.String())
		require.True(t, line.Balance.Valid)
		balances = append(balances, decimalText(t, line.Balance.Value))
	}
	assert.Equal(t, []string{"2026-11-01", "2026-11-03", "2026-11-09", "2026-11-12", "2026-11-28"}, dates)
	assert.Equal(t, []string{"960", "760", "800", "700", "3700"}, balances)
	assert.False(t, view.Difference.Valid, "the lines explain the bank's closing balance")
	assert.Equal(t, "FR76current", view.Account.IBAN)
	assert.Equal(t, "alice", view.Account.Holder, "the bank's account name is not a person, so the user's name stands in")
	move := view.Lines[1].Rows[0]
	require.NotNil(t, move.Move)
	assert.True(t, move.BetweenAccounts())
	assert.True(t, move.Move.OtherSideConnected)
}

func TestAnAccountStatementStatesTheDifferenceOnlyWhenTheLinesMissTheBanksClosing(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	fixture.novemberBalances(t, "3650.00")

	view := fixture.statement(t, fixture.current, "2026-11-01", "2026-11-30")

	require.True(t, view.Difference.Valid)
	assert.Equal(t, "-50", decimalText(t, view.Difference.Value))
}

func TestAnAccountStatementWithoutAnEarlierBankBalanceHasNoRunningBalanceOrDifference(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	fixture.bankBalance(t, fixture.current, "CLBD", "2026-11-30", "3700.00")

	view := fixture.statement(t, fixture.current, "2026-11-01", "2026-11-30")

	assert.Nil(t, view.Opening)
	require.NotNil(t, view.Closing)
	assert.False(t, view.Difference.Valid)
	for _, line := range view.Lines {
		assert.False(t, line.Balance.Valid)
	}
}

func TestAnAccountStatementGroupsSameDayCardPaymentsIntoOneLine(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("C1", "2026-11-02", "3.50", "DBIT", "", "CARTE 02/11/26 OVERLOOK"),
		ledgerLine("C2", "2026-11-02", "18.00", "DBIT", "", "CARTE 02/11/26 OVERLOOK"),
		ledgerLine("C3", "2026-11-02", "4.32", "DBIT", "", "CARTE 02/11/26 U EXPRESS"),
		ledgerLine("DD", "2026-11-02", "200.00", "DBIT", "Advanzia Bank", "PRLV SEPA ADVANZIA BANK"),
		ledgerLine("C4", "2026-11-03", "4.50", "DBIT", "", "CARTE 03/11/26 LE BAREXPO"),
	)
	fixture.regroup(t)

	view := fixture.statement(t, fixture.current, "2026-11-01", "2026-11-30")

	require.Len(t, view.Lines, 3)
	byMethod := map[string]store.StatementLine{}
	for _, line := range view.Lines {
		byMethod[line.Date.String()+" "+string(line.Rows[0].Method)] = line
	}
	cards := byMethod["2026-11-02 card"]
	assert.True(t, cards.Grouped())
	assert.Len(t, cards.Rows, 3)
	assert.Len(t, cards.Payees, 2, "the same payee is named once")
	assert.Equal(t, "25.82", decimalText(t, cards.Amount))
	assert.Equal(t, store.DirectionDebit, cards.Direction)
	debit := byMethod["2026-11-02 "+string(ledger.DirectDebitMethod)]
	assert.False(t, debit.Grouped(), "a direct debit on the same day stays on its own line")
	assert.Equal(t, "200", decimalText(t, debit.Amount))
	lone := byMethod["2026-11-03 card"]
	assert.False(t, lone.Grouped(), "a lone card payment is not grouped")
	assert.Equal(t, "4.5", decimalText(t, lone.Amount))
	assert.Equal(t, "230.32", decimalText(t, view.Out))
}

func TestTheAllAccountsStatementListsAMoveOnceAndLeavesItOutOfMoneyInAndOut(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	dollars := fixture.addTypedAccount(t, "dollars", "USD", "CACC")
	usd := ledgerLine("USD-1", "2026-11-20", "12.00", "DBIT", "Diner", "CARTE 20/11/26 DINER")
	usd.TransactionAmount.Currency = "USD"
	fixture.bankSends(t, dollars, usd)
	fixture.regroup(t)

	view, err := store.AllAccountsStatement(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), day(t, "2026-11-01"), day(t, "2026-11-30"))
	require.NoError(t, err)

	require.Len(t, view.Rows, 6, "the move between current and savings is one row")
	var moves int
	for i, row := range view.Rows {
		if row.BetweenAccounts() {
			moves++
		}
		if i > 0 {
			assert.LessOrEqual(t, view.Rows[i-1].Date.String(), row.Date.String(), "rows are in date order")
		}
	}
	assert.Equal(t, 1, moves)
	require.Len(t, view.Totals, 2)
	eur, usdTotals := view.Totals[0], view.Totals[1]
	assert.Equal(t, "EUR", eur.Currency)
	assert.Equal(t, "3040", decimalText(t, eur.In))
	assert.Equal(t, "140", decimalText(t, eur.Out))
	assert.Equal(t, "2900", decimalText(t, eur.Net))
	assert.Equal(t, "200", decimalText(t, eur.BetweenAccounts))
	assert.Equal(t, "USD", usdTotals.Currency)
	assert.Equal(t, "12", decimalText(t, usdTotals.Out))
	assert.Equal(t, "-12", decimalText(t, usdTotals.Net))
	assert.Equal(t, "0", decimalText(t, usdTotals.BetweenAccounts))
	assert.Equal(t, []string{"Bank"}, view.Banks)
}

func TestAReceiptShowsThePaidOnAndBookedDatesAndCardOnlyWhenTheyApply(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("LATE", "2026-11-30", "17.60", "DBIT", "", "CARTE 29/11/26 STARBUCKS CB*4821"),
		ledgerLine("SAME", "2026-11-30", "5.00", "DBIT", "", "CARTE 30/11/26 NAVIGO CB*4821"),
		ledgerLine("DEBIT", "2026-11-17", "20.20", "DBIT", "Free Mobile", "PRLV SEPA FREE MOBILE ECH/031226 MDT/FMM1234567 REF/0099887766"),
	)
	fixture.regroup(t)

	late := fixture.receipt(t, fixture.current, "LATE")
	require.True(t, late.PaidOn.Valid)
	require.True(t, late.BookedOn.Valid)
	assert.Equal(t, "2026-11-29", late.PaidOn.Value.String())
	assert.Equal(t, "2026-11-30", late.BookedOn.Value.String())
	assert.Equal(t, "4821", late.CardTail)
	assert.Empty(t, late.Mandate)
	assert.Equal(t, store.ReceiptAccount{Name: late.Row.Account, IBAN: "FR76current"}, late.Account)
	assert.Equal(t, []string{"CARTE 29/11/26 STARBUCKS CB*4821"}, late.Description)
	assert.False(t, late.Pending)
	assert.Nil(t, late.Counter)

	same := fixture.receipt(t, fixture.current, "SAME")
	assert.False(t, same.PaidOn.Valid, "paid and booked the same day")
	assert.False(t, same.BookedOn.Valid)

	debit := fixture.receipt(t, fixture.current, "DEBIT")
	assert.Equal(t, "FMM1234567", debit.Mandate)
	assert.Empty(t, debit.CardTail)
	assert.Equal(t, ledger.DirectDebitMethod, debit.Row.Method)
}

func TestAReceiptOfAMoveNamesTheOtherAccountItsIBANAndWhenItArrived(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	toSavings := ledgerLine("MOVE-OUT", "2026-11-12", "200.00", "DBIT", "Me", "VIR SEPA Epargne")
	toSavings.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	fixture.bankSends(t, fixture.current, toSavings)
	fixture.bankSends(t, fixture.savings, ledgerLine("MOVE-IN", "2026-11-13", "200.00", "CRDT", "Me", "VIR SEPA Epargne"))
	fixture.regroup(t)
	names, err := store.AccountNames(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead))
	require.NoError(t, err)

	move := fixture.receipt(t, fixture.current, "MOVE-OUT")

	require.NotNil(t, move.Counter)
	assert.Equal(t, store.ReceiptAccount{Name: names[fixture.savings.id].DisplayName, IBAN: "FR76savings"}, move.Counter.ReceiptAccount)
	require.True(t, move.Counter.BookedOn.Valid)
	assert.Equal(t, "2026-11-13", move.Counter.BookedOn.Value.String())
	assert.Equal(t, names[fixture.current.id].DisplayName, move.Row.Move.From)
}

func TestAReceiptOfAOneSidedMoveHasNoArrivalDate(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardRepaidFromCurrentSeenOnlyOnTheCard(t)

	repayment := fixture.receipt(t, fixture.card, "REPAY")

	require.NotNil(t, repayment.Counter)
	assert.Equal(t, "FR76current", repayment.Counter.IBAN)
	assert.False(t, repayment.Counter.BookedOn.Valid, "the current account never reported its side")
}

func (f ledgerFixture) renameAccount(t *testing.T, account syncAccount, name string) {
	t.Helper()
	_, err := f.env.System.Accounts.UpdateMany(context.Background(), store.Accounts.ID.Eq(account.id), store.Accounts.UpdateMany(store.Accounts.Name.Set(name)))
	require.NoError(t, err)
}

func TestAReceiptLabelsACardPaymentWithTheCardAccountsProduct(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.renameAccount(t, fixture.card, "Carte Visa Ultim - MME DUPONT MARIE")
	fixture.bankSends(t, fixture.card, ledgerLine("CARD", "2026-11-30", "17.60", "DBIT", "", "CARTE 29/11/26 STARBUCKS CB*4821"))
	fixture.bankSends(t, fixture.current, ledgerLine("ON-CURRENT", "2026-11-30", "5.00", "DBIT", "", "CARTE 30/11/26 KIOSK CB*4821"))
	fixture.regroup(t)

	card := fixture.receipt(t, fixture.card, "CARD")
	assert.Equal(t, "Visa Ultim", card.CardLabel)
	assert.Equal(t, "4821", card.CardTail)
	onCurrent := fixture.receipt(t, fixture.current, "ON-CURRENT")
	assert.Empty(t, onCurrent.CardLabel, "a current account is not a card")
	assert.Equal(t, "4821", onCurrent.CardTail)
}

func TestAReceiptOfACardWithoutATailOrProductUsesTheCardAccountsName(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.renameAccount(t, fixture.card, "American Express")
	fixture.bankSends(t, fixture.card, ledgerLine("AMEX", "2026-11-28", "30.55", "DBIT", "Uber Eats", "UBER EATS"))
	fixture.regroup(t)

	amex := fixture.receipt(t, fixture.card, "AMEX")

	assert.Equal(t, ledger.CardMethod, amex.Row.Method)
	assert.Equal(t, "American Express", amex.CardLabel)
	assert.Empty(t, amex.CardTail)
}

func TestAReceiptLinksARefundAndItsPurchaseBothWays(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	refund := fixture.receipt(t, fixture.current, "SNCF-2")
	purchase := fixture.receipt(t, fixture.current, "SNCF-1")
	salary := fixture.receipt(t, fixture.current, "SALARY")

	require.NotNil(t, refund.RefundOf)
	assert.Equal(t, purchase.Row.EventID, refund.RefundOf.EventID)
	assert.Equal(t, "2026-11-01", refund.RefundOf.Date.String())
	assert.Equal(t, "40", decimalText(t, refund.RefundOf.Amount.Amount))
	assert.Empty(t, refund.RefundedBy)
	require.Len(t, purchase.RefundedBy, 1)
	assert.Equal(t, refund.Row.EventID, purchase.RefundedBy[0].EventID)
	assert.Equal(t, "2026-11-09", purchase.RefundedBy[0].Date.String())
	assert.Nil(t, purchase.RefundOf)
	assert.Nil(t, salary.RefundOf)
	assert.Empty(t, salary.RefundedBy)
}

func TestAReceiptIsPendingOnlyWhileTheBankHasNotBookedIt(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	waiting := ledgerLine("WAIT", "2026-11-30", "9.00", "DBIT", "", "CARTE 30/11/26 BAKERY")
	waiting.Status = "PDNG"
	fixture.bankSends(t, fixture.current, waiting, ledgerLine("DONE", "2026-11-29", "4.00", "DBIT", "", "CARTE 29/11/26 KIOSK"))
	fixture.regroup(t)

	assert.True(t, fixture.receipt(t, fixture.current, "WAIT").Pending)
	assert.False(t, fixture.receipt(t, fixture.current, "DONE").Pending)
}

func TestAReceiptNamesTheBanksHolderWhenItIsAPerson(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.renameAccount(t, fixture.current, "M ALICE LIDDELL")
	fixture.bankSends(t, fixture.current, ledgerLine("SHOP", "2026-11-02", "3.00", "DBIT", "", "CARTE 02/11/26 SHOP"))
	fixture.regroup(t)

	assert.Equal(t, "M ALICE LIDDELL", fixture.receipt(t, fixture.current, "SHOP").Holder)
}

func TestAReceiptLinksTheRecurringSeriesHoldingThePayment(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	recurring := newRecurringLedger(t, env, alice)
	ids := recurring.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	recurring.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeRead)

	view, err := store.Receipt(context.Background(), caller, ids[2])
	require.NoError(t, err)

	require.NotNil(t, view.Recurring)
	series, held := seriesOfEvent(t, caller, ids[2])
	require.True(t, held)
	assert.Equal(t, series, view.Recurring.SeriesID)
	assert.NotEmpty(t, view.Recurring.Name)
	assert.Equal(t, store.RecurringMonthly, view.Recurring.Frequency)
	assert.Equal(t, "2026-09-05", view.Recurring.FirstSeen.String(), "the series' earliest payment")
}

func TestDocumentsRefuseAnotherUsersAccountAndTransaction(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)
	bob := fixture.env.AddUser(t, "bob", store.RoleMember)
	asBob := fixture.env.Caller(t, bob, store.ScopeRead)
	ctx := context.Background()

	_, err := store.AccountStatement(ctx, asBob, fixture.current.id, day(t, "2026-11-01"), day(t, "2026-11-30"))
	assert.ErrorContains(t, err, "the account does not exist")
	_, err = store.Receipt(ctx, asBob, fixture.eventOf(t, fixture.recordID(t, fixture.current, "SALARY")).id)
	assert.ErrorContains(t, err, "the transaction does not exist")
	everything, err := store.AllAccountsStatement(ctx, asBob, day(t, "2026-11-01"), day(t, "2026-11-30"))
	require.NoError(t, err)
	assert.Empty(t, everything.Rows)
	assert.Empty(t, everything.Totals)
}

func TestAStatementRefusesAPeriodThatEndsBeforeItStarts(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")

	_, err := store.AccountStatement(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), fixture.current.id, day(t, "2026-11-30"), day(t, "2026-11-01"))

	assert.ErrorContains(t, err, "the period must end on or after its first day")
}

func TestEveryStatementRefusesAPeriodLongerThan366Days(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	caller := fixture.env.Caller(t, fixture.user, store.ScopeRead)

	_, accountErr := store.AccountStatement(context.Background(), caller, fixture.current.id, day(t, "2025-01-01"), day(t, "2026-01-02"))
	_, allErr := store.AllAccountsStatement(context.Background(), caller, day(t, "2025-01-01"), day(t, "2026-01-02"))
	_, leapYearErr := store.AllAccountsStatement(context.Background(), caller, day(t, "2024-01-01"), day(t, "2024-12-31"))

	assert.ErrorContains(t, accountErr, "the period must not exceed 366 days")
	assert.ErrorContains(t, allErr, "the period must not exceed 366 days")
	assert.NoError(t, leapYearErr)
}

func TestAOneSidedMoveInReadsFromTheOtherAccountAndShowsOnBothStatements(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardRepaidFromCurrentSeenOnlyOnTheCard(t)
	names, err := store.AccountNames(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead))
	require.NoError(t, err)
	current, card := names[fixture.current.id].DisplayName, names[fixture.card.id].DisplayName

	onCard := fixture.statement(t, fixture.card, "2026-12-01", "2026-12-31")
	onCurrent := fixture.statement(t, fixture.current, "2026-12-01", "2026-12-31")
	everything, err := store.AllAccountsStatement(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), day(t, "2026-12-01"), day(t, "2026-12-31"))
	require.NoError(t, err)

	require.Len(t, onCard.Lines, 1)
	repayment := onCard.Lines[0].Rows[0]
	require.NotNil(t, repayment.Move)
	assert.Equal(t, store.DocumentMove{From: current, To: card, OtherSideConnected: true}, *repayment.Move)
	assert.Equal(t, store.DirectionCredit, onCard.Lines[0].Direction)
	require.Len(t, onCurrent.Lines, 1, "the side the current account never reported still left it")
	assert.Equal(t, store.DirectionDebit, onCurrent.Lines[0].Direction)
	assert.Equal(t, "500", decimalText(t, onCurrent.Out))
	require.Len(t, everything.Rows, 1, "the move is listed once across every account")
	assert.Equal(t, store.DocumentMove{From: current, To: card, OtherSideConnected: true}, *everything.Rows[0].Move)
}

func TestARowShowsTheOriginalForeignAmountFromTheBankFieldFirstThenTheExchangeLine(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	instructed := ledgerLine("TFL-1", "2026-11-30", "3.72", "DBIT", "", "CARTE 30/11/26 TFL CONTACTLESS CHARGE\n3,10 GBP / 1 euro = 0,833333333")
	instructed.ExchangeRate = &enablebanking.ExchangeRate{InstructedAmount: &enablebanking.Amount{Amount: "2.95", Currency: "GBP"}}
	fixture.bankSends(t, fixture.current,
		instructed,
		ledgerLine("TFL-2", "2026-12-02", "12.62", "DBIT", "", "CARTE 02/12/26 TFL TRAVEL CHARGE\n10,50 GBP / 1 euro = 0,832012678"),
		ledgerLine("PARK", "2026-12-01", "59.24", "DBIT", "", "CARTE 01/12/26 VMS St James Park CB*4821\n49,40 GBP / 1 euro = 0,833896016"),
		ledgerLine("HOME", "2026-12-03", "4.47", "DBIT", "", "CARTE 03/12/26 ICONIC CB*4821"),
	)
	fixture.regroup(t)

	fromField := fixture.receipt(t, fixture.current, "TFL-1").Row.Original
	fromLine := fixture.receipt(t, fixture.current, "TFL-2").Row.Original
	park := fixture.receipt(t, fixture.current, "PARK").Row.Original
	home := fixture.receipt(t, fixture.current, "HOME").Row.Original

	require.NotNil(t, fromField)
	assert.Equal(t, "GBP", fromField.Currency)
	assert.Equal(t, "2.95", decimalText(t, fromField.Amount), "the bank's instructed amount wins over the wording")
	require.NotNil(t, fromLine)
	assert.Equal(t, "GBP", fromLine.Currency)
	assert.Equal(t, "10.5", decimalText(t, fromLine.Amount))
	require.NotNil(t, park)
	assert.Equal(t, "49.4", decimalText(t, park.Amount))
	assert.Nil(t, home)
}

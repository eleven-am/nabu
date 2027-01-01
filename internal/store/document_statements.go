package store

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/ledger"
)

// statementOperation names the account statement operation in refusals.
const statementOperation = "accountStatement"

var (
	refuseUnknownStatementAccount = refusal{"UNKNOWN_ACCOUNT", statementOperation, "accountId", "the account does not exist"}.err
	refuseBackwardsPeriod         = refusal{"INVALID_PERIOD", statementOperation, "to", "the period must end on or after its first day"}.err
	refuseOverlongPeriod          = refusal{"INVALID_PERIOD", statementOperation, "to", fmt.Sprintf("the period must not exceed %d days", maxStatementDays)}.err
)

const (
	// maxStatementDays is the longest period a statement may cover.
	maxStatementDays = 366
	hoursPerDay      = 24
)

// checkStatementPeriod refuses with INVALID_PERIOD when the period ends before it
// starts or lasts more than maxStatementDays days.
func checkStatementPeriod(from, to golem.Date) error {
	switch days := periodDays(from, to); {
	case days < 1:
		return refuseBackwardsPeriod(nil)
	case days > maxStatementDays:
		return refuseOverlongPeriod(nil)
	}
	return nil
}

// periodDays counts the days from from to to, both included.
func periodDays(from, to golem.Date) int {
	return int(dayOf(to).Sub(dayOf(from)).Hours()/hoursPerDay) + 1
}

// StatementBalance is the bank's balance of an account at the end of a day.
type StatementBalance struct {
	Amount golem.Decimal
	On     golem.Date
}

// StatementAccount is the account a statement is about: display name, bank, IBAN,
// the holder's name and the currency.
type StatementAccount struct {
	Name     string
	Bank     string
	IBAN     string
	Holder   string
	Currency string
}

// StatementLine is one line of an account statement: a day with one transaction,
// or with all the card payments of that day grouped. Balance is the running
// balance after the line, set only when the statement has an opening balance.
type StatementLine struct {
	Date      golem.Date
	Rows      []DocumentRow
	Payees    []string
	Amount    golem.Decimal
	Direction Direction
	Balance   golem.Null[golem.Decimal]
}

// Grouped reports whether the line stands for several grouped transactions.
func (line StatementLine) Grouped() bool {
	return len(line.Rows) > 1
}

// AccountStatementView is the statement of one account over a period: its opening
// and closing bank balances when known, its lines, the totals in and out, and
// Difference, the amount by which the bank's closing balance differs from the
// opening balance plus the lines, set only when they do not agree.
type AccountStatementView struct {
	Account     StatementAccount
	From        golem.Date
	To          golem.Date
	GeneratedOn golem.Date
	Opening     *StatementBalance
	Closing     *StatementBalance
	Lines       []StatementLine
	In          golem.Decimal
	Out         golem.Decimal
	Difference  golem.Null[golem.Decimal]
}

// CurrencyStatementTotals is the total money in, out, the net of both and the
// total moved between own accounts, for one currency.
type CurrencyStatementTotals struct {
	Currency        string
	In              golem.Decimal
	Out             golem.Decimal
	Net             golem.Decimal
	BetweenAccounts golem.Decimal
}

// AllAccountsStatementView is a statement across all of the user's accounts over a
// period: the holder, the banks, every booked transaction and totals per
// currency.
type AllAccountsStatementView struct {
	From        golem.Date
	To          golem.Date
	GeneratedOn golem.Date
	Holder      string
	Banks       []string
	Rows        []DocumentRow
	Totals      []CurrencyStatementTotals
}

// AccountStatement builds the statement of one of the caller's accounts for the
// days from to to inclusive. It lists booked movements only, grouping several card
// payments of one day into one line. It writes nothing. It refuses with
// INVALID_PERIOD for a backwards or longer than 366 day period and UNKNOWN_ACCOUNT
// when the caller has no such account.
func AccountStatement(ctx context.Context, caller *Caller[Principal], accountID golem.UUID, from, to golem.Date) (AccountStatementView, error) {
	if err := checkStatementPeriod(from, to); err != nil {
		return AccountStatementView{}, err
	}
	account, err := statementAccountOf(ctx, caller, accountID)
	if err != nil {
		return AccountStatementView{}, err
	}
	view := AccountStatementView{Account: account.shown, From: from, To: to}
	if view.GeneratedOn, err = viewerToday(ctx); err != nil {
		return AccountStatementView{}, err
	}
	days, err := reconcilableBalancesOf(ctx, caller.Balances, []ownAccount{account.own})
	if err != nil {
		return AccountStatementView{}, err
	}
	view.Opening, view.Closing = bankBalancesAround(days[accountID], from, to)
	lines, err := bookedAccountLinesOf(ctx, caller, []ownAccount{account.own}, movementsBetween(from, to))
	if err != nil {
		return AccountStatementView{}, err
	}
	rows, err := accountSideRowsOf(ctx, caller, account.shown, lines[accountID])
	if err != nil {
		return AccountStatementView{}, err
	}
	if view.Lines, err = statementLinesOf(rows); err != nil {
		return AccountStatementView{}, err
	}
	return view.withTotals()
}

// statementAccount pairs the ledger view of an account with how a statement shows
// it.
type statementAccount struct {
	own   ownAccount
	shown StatementAccount
}

// statementAccountOf reads one of the caller's accounts and its display name and
// holder. It refuses with UNKNOWN_ACCOUNT when the caller has no such account.
func statementAccountOf(ctx context.Context, caller *Caller[Principal], accountID golem.UUID) (statementAccount, error) {
	row, found, err := caller.Accounts.FindFirst(ctx, Accounts.Where(Accounts.ID.Eq(accountID)),
		Accounts.Select(Accounts.ID, Accounts.UserID, Accounts.BankSessionID, Accounts.AccountType, Accounts.Currency, Accounts.UpdatedAt, Accounts.IBAN, Accounts.Name))
	if err != nil {
		return statementAccount{}, err
	}
	if !found {
		return statementAccount{}, refuseUnknownStatementAccount(nil)
	}
	own, err := ownAccountOf(row)
	if err != nil {
		return statementAccount{}, err
	}
	fields := rowFields[Account]{row: row}
	userID, iban, bankAccountName := required(&fields, Accounts.UserID), required(&fields, Accounts.IBAN), required(&fields, Accounts.Name)
	if fields.err != nil {
		return statementAccount{}, fields.err
	}
	names, err := AccountNames(ctx, caller)
	if err != nil {
		return statementAccount{}, err
	}
	holder, err := accountHolderOf(ctx, caller, userID, bankAccountName)
	if err != nil {
		return statementAccount{}, err
	}
	name := names[accountID]
	return statementAccount{own: own, shown: StatementAccount{Name: name.DisplayName, Bank: name.Bank, IBAN: iban, Holder: holder, Currency: own.currency}}, nil
}

// accountHolderOf returns the holder's name: the first bank account name that
// looks like a person's name, otherwise the user's username, empty when the user
// cannot be read.
func accountHolderOf(ctx context.Context, caller *Caller[Principal], userID golem.UUID, bankAccountNames ...string) (string, error) {
	for _, name := range bankAccountNames {
		if ledger.HolderCandidateOf(name) != nil {
			return strings.TrimSpace(name), nil
		}
	}
	user, found, err := caller.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(userID)), Users.Select(Users.Username))
	if err != nil || !found {
		return "", err
	}
	return selectedValue(user, Users.Username)
}

// bankBalancesAround picks from daily balances the last one before from as the
// opening balance and the last one up to and including to as the closing balance.
// Either is nil when no balance is that early.
func bankBalancesAround(days []banking.DailyBalance, from, to golem.Date) (*StatementBalance, *StatementBalance) {
	var opening, closing *StatementBalance
	for _, day := range days {
		if compareDays(day.Date, from) < 0 {
			opening = &StatementBalance{Amount: day.Amount, On: day.Date}
		}
		if compareDays(day.Date, to) <= 0 {
			closing = &StatementBalance{Amount: day.Amount, On: day.Date}
		}
	}
	return opening, closing
}

// accountSideRowsOf builds the rows of an account's movements ordered by day and
// event, each showing the movement's own day, amount, direction and the account's
// currency and name.
func accountSideRowsOf(ctx context.Context, caller *Caller[Principal], account StatementAccount, lines []accountMovement) ([]DocumentRow, error) {
	slices.SortStableFunc(lines, func(a, b accountMovement) int {
		return cmp.Or(compareDays(a.movement.Date, b.movement.Date), strings.Compare(a.eventID.String(), b.eventID.String()))
	})
	rowsByEvent, err := documentRowsByID(ctx, caller, eventIDsOf(lines))
	if err != nil {
		return nil, err
	}
	rows := make([]DocumentRow, len(lines))
	for i, line := range lines {
		row := rowsByEvent[line.eventID]
		row.Date, row.Amount, row.Direction, row.Currency, row.Account = line.movement.Date, line.movement.Amount, Direction(line.movement.Direction), account.Currency, account.Name
		rows[i] = row
	}
	return rows, nil
}

// eventIDsOf lists the distinct event IDs of the movements in order of first
// appearance.
func eventIDsOf(lines []accountMovement) []golem.UUID {
	seen := make(map[golem.UUID]bool, len(lines))
	var ids []golem.UUID
	for _, line := range lines {
		if !seen[line.eventID] {
			seen[line.eventID] = true
			ids = append(ids, line.eventID)
		}
	}
	return ids
}

// documentRowsByID builds the rows of the caller's events with the given IDs,
// keyed by event ID.
func documentRowsByID(ctx context.Context, caller *Caller[Principal], eventIDs []golem.UUID) (map[golem.UUID]DocumentRow, error) {
	events, err := documentEventsByID(ctx, caller, eventIDs)
	if err != nil {
		return nil, err
	}
	rows, err := documentRowsOf(ctx, caller, slices.Collect(maps.Values(events)))
	if err != nil {
		return nil, err
	}
	byID := make(map[golem.UUID]DocumentRow, len(rows))
	for _, row := range rows {
		byID[row.EventID] = row
	}
	return byID, nil
}

// documentRowsOf builds one row for each event, in the same order.
func documentRowsOf(ctx context.Context, caller *Caller[Principal], events []documentEvent) ([]DocumentRow, error) {
	sources, err := documentSourcesOf(ctx, caller, events)
	if err != nil {
		return nil, err
	}
	rows := make([]DocumentRow, len(events))
	for i, event := range events {
		if rows[i], err = sources.rowOf(event); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// statementLinesOf turns rows ordered by day into statement lines. Within a day,
// more than one card payment becomes one grouped line at the position of the first;
// every other row is a line of its own.
func statementLinesOf(rows []DocumentRow) ([]StatementLine, error) {
	var lines []StatementLine
	for _, day := range rowsByDay(rows) {
		cards := slices.DeleteFunc(slices.Clone(day), func(row DocumentRow) bool { return !row.cardPayment() })
		grouped := false
		for _, row := range day {
			if len(cards) > 1 && row.cardPayment() {
				if !grouped {
					line, err := groupedLineOf(cards)
					if err != nil {
						return nil, err
					}
					lines, grouped = append(lines, line), true
				}
				continue
			}
			lines = append(lines, StatementLine{Date: row.Date, Rows: []DocumentRow{row}, Payees: []string{row.Payee}, Amount: row.Amount, Direction: row.Direction})
		}
	}
	return lines, nil
}

// rowsByDay splits rows already ordered by day into one slice per day.
func rowsByDay(rows []DocumentRow) [][]DocumentRow {
	var days [][]DocumentRow
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].Date == rows[start].Date {
			end++
		}
		days, start = append(days, rows[start:end]), end
	}
	return days
}

// groupedLineOf makes the single debit line of several card payments: the sum of
// their amounts and the distinct payees.
func groupedLineOf(cards []DocumentRow) (StatementLine, error) {
	line := StatementLine{Date: cards[0].Date, Rows: cards, Direction: DirectionDebit}
	total := newAmountTally()
	for _, card := range cards {
		total.add(card.Amount)
		if !slices.Contains(line.Payees, card.Payee) {
			line.Payees = append(line.Payees, card.Payee)
		}
	}
	var err error
	line.Amount, err = total.decimal()
	return line, err
}

// withTotals returns the view with the totals in and out, the running balance of
// each line when there is an opening balance, and Difference when the closing
// balance disagrees with the lines.
func (view AccountStatementView) withTotals() (AccountStatementView, error) {
	in, out, running := newAmountTally(), newAmountTally(), newAmountTally()
	if view.Opening != nil {
		running.add(view.Opening.Amount)
	}
	for i, line := range view.Lines {
		if line.Direction == DirectionCredit {
			in.add(line.Amount)
		} else {
			out.add(line.Amount)
		}
		running.addMoved(line.Amount, line.Direction)
		if view.Opening == nil {
			continue
		}
		balance, err := running.decimal()
		if err != nil {
			return AccountStatementView{}, err
		}
		view.Lines[i].Balance = golem.Null[golem.Decimal]{Value: balance, Valid: true}
	}
	var err error
	if view.In, err = in.decimal(); err != nil {
		return AccountStatementView{}, err
	}
	if view.Out, err = out.decimal(); err != nil {
		return AccountStatementView{}, err
	}
	if view.Opening == nil || view.Closing == nil {
		return view, nil
	}
	closing := newAmountTally()
	closing.add(view.Closing.Amount)
	gap := closing.minus(running)
	if gap.isZero() {
		return view, nil
	}
	difference, err := gap.decimal()
	view.Difference = golem.Null[golem.Decimal]{Value: difference, Valid: true}
	return view, err
}

// AllAccountsStatement builds the statement of every account of the caller for
// the days from to to inclusive: all booked transactions in that period, ordered
// by day, with totals per currency. It writes nothing. It refuses with
// INVALID_PERIOD for a backwards or longer than 366 day period.
func AllAccountsStatement(ctx context.Context, caller *Caller[Principal], from, to golem.Date) (AllAccountsStatementView, error) {
	if err := checkStatementPeriod(from, to); err != nil {
		return AllAccountsStatementView{}, err
	}
	view := AllAccountsStatementView{From: from, To: to}
	var err error
	if view.GeneratedOn, err = viewerToday(ctx); err != nil {
		return AllAccountsStatementView{}, err
	}
	events, err := ownDocumentEvents(ctx, caller, golem.And(Events.Status.Eq(RecordBooked), Events.Date.GTE(from), Events.Date.LTE(to)))
	if err != nil {
		return AllAccountsStatementView{}, err
	}
	slices.SortFunc(events, func(a, b documentEvent) int {
		return cmp.Or(compareDays(a.date, b.date), strings.Compare(a.id.String(), b.id.String()))
	})
	if view.Rows, err = documentRowsOf(ctx, caller, events); err != nil {
		return AllAccountsStatementView{}, err
	}
	if view.Totals, err = currencyTotalsOf(view.Rows); err != nil {
		return AllAccountsStatementView{}, err
	}
	view.Holder, view.Banks, err = statementOwnerOf(ctx, caller)
	return view, err
}

// currencyTally accumulates the money in, out and moved between accounts of one
// currency.
type currencyTally struct {
	in, out, between amountTally
}

// currencyTotalsOf totals rows per currency, ordered by currency code: moves
// count as between accounts, credits as in and debits as out.
func currencyTotalsOf(rows []DocumentRow) ([]CurrencyStatementTotals, error) {
	tallies := map[string]*currencyTally{}
	for _, row := range rows {
		tally, seen := tallies[row.Currency]
		if !seen {
			tally = &currencyTally{in: newAmountTally(), out: newAmountTally(), between: newAmountTally()}
			tallies[row.Currency] = tally
		}
		switch {
		case row.BetweenAccounts():
			tally.between.add(row.Amount)
		case row.Direction == DirectionCredit:
			tally.in.add(row.Amount)
		default:
			tally.out.add(row.Amount)
		}
	}
	totals := make([]CurrencyStatementTotals, 0, len(tallies))
	for _, currency := range slices.Sorted(maps.Keys(tallies)) {
		total, err := tallies[currency].totals(currency)
		if err != nil {
			return nil, err
		}
		totals = append(totals, total)
	}
	return totals, nil
}

// totals converts the tally of a currency into CurrencyStatementTotals, with the
// net as in minus out.
func (tally currencyTally) totals(currency string) (CurrencyStatementTotals, error) {
	net := tally.in.minus(tally.out)
	totals := CurrencyStatementTotals{Currency: currency}
	var err error
	for _, field := range []struct {
		into  *golem.Decimal
		tally amountTally
	}{{&totals.In, tally.in}, {&totals.Out, tally.out}, {&totals.Net, net}, {&totals.BetweenAccounts, tally.between}} {
		if *field.into, err = field.tally.decimal(); err != nil {
			return CurrencyStatementTotals{}, err
		}
	}
	return totals, nil
}

// statementOwnerOf returns the holder name and the distinct banks of the caller's
// accounts. Both are empty when the caller has no accounts.
func statementOwnerOf(ctx context.Context, caller *Caller[Principal]) (string, []string, error) {
	rows, err := caller.Accounts.FindMany(ctx, Accounts.Where(golem.All[Account]()), Accounts.OrderBy(Accounts.ID.Asc()), Accounts.Select(Accounts.ID, Accounts.UserID, Accounts.Name))
	if err != nil || len(rows) == 0 {
		return "", nil, err
	}
	names, err := AccountNames(ctx, caller)
	if err != nil {
		return "", nil, err
	}
	var banks, bankAccountNames []string
	var userID golem.UUID
	for _, row := range rows {
		fields := rowFields[Account]{row: row}
		id, bankAccountName := required(&fields, Accounts.ID), required(&fields, Accounts.Name)
		userID = required(&fields, Accounts.UserID)
		if fields.err != nil {
			return "", nil, fields.err
		}
		bankAccountNames = append(bankAccountNames, bankAccountName)
		if bank := names[id].Bank; !slices.Contains(banks, bank) {
			banks = append(banks, bank)
		}
	}
	holder, err := accountHolderOf(ctx, caller, userID, bankAccountNames...)
	return holder, banks, err
}

package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/recurring"
)

type plannedBill struct {
	currency string
	payer    golem.Null[golem.UUID]
	dues     []recurring.Bill
}

type accountDues struct {
	accountID golem.UUID
	amounts   []golem.Decimal
}

// UpcomingBills totals, per currency, the bills the calling user's active recurring series
// will charge within the upcoming window (recurring.UpcomingWindowDays days from today in
// the viewer's time zone), and lists the paying accounts whose current balance would not
// cover them. Series in unusable currencies are skipped; at most 20 currencies are shown,
// the rest counted as omitted. It only reads, through the Principal caller, and returns
// ErrSystemNotBound when no system is bound.
func UpcomingBills(ctx context.Context, caller *Caller[Principal], _ UpcomingBillsArgs) (UpcomingBillsResult, error) {
	today, err := viewerToday(ctx)
	if err != nil {
		return UpcomingBillsResult{}, err
	}
	bills, err := plannedBills(ctx, caller, today)
	if err != nil {
		return UpcomingBillsResult{}, err
	}
	byCurrency := make(map[string][]plannedBill)
	for _, bill := range bills {
		byCurrency[bill.currency] = append(byCurrency[bill.currency], bill)
	}
	currencies := make([]string, 0, len(byCurrency))
	for currency := range byCurrency {
		currencies = append(currencies, currency)
	}
	slices.Sort(currencies)
	shown, omitted := withinBound(currencies, maxSummaryCurrencies)
	upcoming := UpcomingBillsResult{Currencies: make([]CurrencyUpcomingBills, 0, len(shown)), OmittedCurrencies: omitted}
	for _, currency := range shown {
		summary, err := summarizeBills(ctx, caller, currency, byCurrency[currency])
		if err != nil {
			return UpcomingBillsResult{}, err
		}
		upcoming.Currencies = append(upcoming.Currencies, summary)
	}
	return upcoming, nil
}

func plannedBills(ctx context.Context, caller *Caller[Principal], today golem.Date) ([]plannedBill, error) {
	records, err := loadSeriesRecords(ctx, caller.RecurringSerieses, RecurringSerieses.Status.Eq(RecurringActive))
	if err != nil {
		return nil, err
	}
	payers, err := payingAccounts(ctx, records)
	if err != nil {
		return nil, err
	}
	var bills []plannedBill
	for _, record := range records {
		if !banking.IsUsableCurrency(record.currency) {
			continue
		}
		dues, err := recurring.Upcoming(record.series(), today, recurring.UpcomingWindowDays)
		if err != nil {
			return nil, err
		}
		if len(dues) > 0 {
			bills = append(bills, plannedBill{currency: record.currency, payer: payers[record.id], dues: dues})
		}
	}
	return bills, nil
}

func payingAccounts(ctx context.Context, records []seriesRecord) (map[golem.UUID]golem.Null[golem.UUID], error) {
	payers := make(map[golem.UUID]golem.Null[golem.UUID], len(records))
	if len(records) == 0 {
		return payers, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	seriesIDs := make([]golem.UUID, len(records))
	for i, record := range records {
		seriesIDs[i] = record.id
	}
	merchants, err := seriesMerchants(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	payments, err := lastPayments(ctx, system, merchants)
	if err != nil {
		return nil, err
	}
	for seriesID, merchant := range merchants {
		if payment, paid := payments[merchant]; paid {
			payers[seriesID] = golem.Null[golem.UUID]{Value: payment.accountID, Valid: true}
		}
	}
	return payers, nil
}

func summarizeBills(ctx context.Context, caller *Caller[Principal], currency string, bills []plannedBill) (CurrencyUpcomingBills, error) {
	var amounts []golem.Decimal
	var count int32
	var perAccount []accountDues
	for _, bill := range bills {
		for _, due := range bill.dues {
			amounts = append(amounts, due.Amount)
			count++
			if bill.payer.Valid {
				perAccount = addAccountDue(perAccount, bill.payer.Value, due.Amount)
			}
		}
	}
	total, err := banking.SumAmounts(amounts)
	if err != nil {
		return CurrencyUpcomingBills{}, err
	}
	shortfalls, err := shortfallsOf(ctx, caller, currency, perAccount)
	if err != nil {
		return CurrencyUpcomingBills{}, err
	}
	shown, omitted := withinBound(shortfalls, maxBillShortfalls)
	return CurrencyUpcomingBills{Currency: currency, Total: total, Count: count, WindowDays: recurring.UpcomingWindowDays, Shortfalls: shown, OmittedShortfalls: omitted}, nil
}

func addAccountDue(perAccount []accountDues, accountID golem.UUID, amount golem.Decimal) []accountDues {
	for i := range perAccount {
		if perAccount[i].accountID == accountID {
			perAccount[i].amounts = append(perAccount[i].amounts, amount)
			return perAccount
		}
	}
	return append(perAccount, accountDues{accountID: accountID, amounts: []golem.Decimal{amount}})
}

func shortfallsOf(ctx context.Context, caller *Caller[Principal], currency string, perAccount []accountDues) ([]BillShortfall, error) {
	shortfalls := []BillShortfall{}
	if len(perAccount) == 0 {
		return shortfalls, nil
	}
	payers, err := payingAccountsOf(ctx, caller.Accounts, perAccount)
	if err != nil {
		return nil, err
	}
	names, err := AccountNames(ctx, caller)
	if err != nil {
		return nil, err
	}
	bankAccountDues := make([]accountDues, 0, len(perAccount))
	accountCurrencies := make(map[golem.UUID]string, len(perAccount))
	for _, dues := range perAccount {
		if payers[dues.accountID].accountType != string(ledger.CardAccount) {
			bankAccountDues = append(bankAccountDues, dues)
			accountCurrencies[dues.accountID] = currency
		}
	}
	filler, err := FillerOnlyAccounts(ctx, caller, accountCurrencies)
	if err != nil {
		return nil, err
	}
	for _, dues := range bankAccountDues {
		balance, known, err := currentBalanceOf(ctx, caller.Balances, filler, dues.accountID, currency)
		if err != nil {
			return nil, err
		}
		if !known {
			continue
		}
		due, err := banking.SumAmounts(dues.amounts)
		if err != nil {
			return nil, err
		}
		order, err := banking.CompareAmounts(balance.amount, due)
		if err != nil {
			return nil, err
		}
		if order < 0 {
			shortfalls = append(shortfalls, BillShortfall{AccountID: dues.accountID, AccountName: names[dues.accountID].DisplayName, Balance: balance.amount, Due: due})
		}
	}
	return shortfalls, nil
}

type payingAccount struct {
	accountType string
}

func payingAccountsOf(ctx context.Context, accounts accountReader, perAccount []accountDues) (map[golem.UUID]payingAccount, error) {
	accountIDs := make([]golem.UUID, len(perAccount))
	for i, dues := range perAccount {
		accountIDs[i] = dues.accountID
	}
	rows, err := accounts.FindMany(ctx,
		Accounts.Where(Accounts.ID.In(accountIDs...)),
		Accounts.Take(len(accountIDs)),
		Accounts.Select(Accounts.ID, Accounts.AccountType),
	)
	if err != nil {
		return nil, err
	}
	payers := make(map[golem.UUID]payingAccount, len(rows))
	for _, row := range rows {
		id, hasID := golem.Value(row, Accounts.ID).Get()
		accountType, hasType := golem.Value(row, Accounts.AccountType).Get()
		if !hasID || !hasType {
			return nil, errIncompleteRow
		}
		payers[id] = payingAccount{accountType: accountType}
	}
	return payers, nil
}

func (r seriesRecord) series() recurring.Series {
	return recurring.Series{
		Tracked:     r.tracked(),
		Price:       r.amount,
		LastSeen:    r.lastSeen,
		Occurrences: int(r.occurrences),
	}
}

// WatchUpcomingSeries is the live-query scope for UpcomingBills' series: all of the actor's
// series. It never fails.
func WatchUpcomingSeries(_ context.Context, actor Actor, _ UpcomingBillsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchUpcomingPayments is the live-query scope for UpcomingBills' payments: all of the
// actor's events. It never fails.
func WatchUpcomingPayments(_ context.Context, actor Actor, _ UpcomingBillsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchUpcomingBalances is the live-query scope for UpcomingBills' balances: all of the
// actor's balances. It never fails.
func WatchUpcomingBalances(_ context.Context, actor Actor, _ UpcomingBillsArgs) (golem.Predicate[Balance], error) {
	return Balances.UserID.Eq(actor.UserID), nil
}

// WatchUpcomingAccounts is the live-query scope for UpcomingBills' accounts: all of the
// actor's accounts. It never fails.
func WatchUpcomingAccounts(_ context.Context, actor Actor, _ UpcomingBillsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

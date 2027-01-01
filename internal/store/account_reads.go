package store

import (
	"cmp"
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

const (
	balanceHistoryMaxDays      = 366
	balanceHistoryMaxRows      = 2000
	balanceHistoryOperation    = "accountBalanceHistory"
	bankConnectionPageRevision = "bank-name-id-asc-1"
)

// BankConnectionPageArgs requests a page of the caller's bank connections.
type BankConnectionPageArgs struct{}

var bankConnectionsByName = rowKeyset[BankSession, string]{
	operation: "bankConnectionPage",
	leading:   BankSessions.AspspName,
	id:        BankSessions.ID,
	order:     BankSessions.OrderBy(BankSessions.AspspName.Asc(), BankSessions.ID.Asc()),
	text: valueText[string]{
		format: func(name string) string { return name },
		parse:  func(name string) (string, error) { return name, nil },
	},
}

// BankConnectionPage lists visible bank connections in bank name and ID order.
func BankConnectionPage(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[BankConnectionPageArgs]) (golem.PageBatch[golem.Row[BankSession]], error) {
	return bankConnectionsByName.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[BankSession]) ([]golem.Row[BankSession], error) {
		return caller.BankSessions.FindMany(ctx, append(options,
			BankSessions.Where(golem.All[BankSession]()), BankSessions.Select(BankSessions.ID, BankSessions.AspspName),
		)...)
	})
}

// BalanceHistoryArgs selects one caller-visible account and an inclusive period.
type BalanceHistoryArgs struct {
	// AccountID identifies the account to inspect.
	AccountID golem.UUID `golem:"graphql=accountId"`
	// From is the first included calendar day.
	From golem.Date
	// To is the last included calendar day, at most 365 days after From.
	To golem.Date
}

// ReadBalanceHistory returns the reported balances for one account, ordered by
// day and balance type. It refuses ranges over 366 days or 2,000 balances.
func ReadBalanceHistory(ctx context.Context, caller *Caller[Principal], args BalanceHistoryArgs) ([]golem.Row[Balance], error) {
	start, end := dayOf(args.From), dayOf(args.To)
	if end.Before(start) {
		return nil, golem.InputError(golem.ReasonInvalidValue, balanceHistoryOperation, "to", "to must not be before from", nil)
	}
	if !end.Before(start.AddDate(0, 0, balanceHistoryMaxDays)) {
		return nil, golem.InputError(golem.ReasonInvalidValue, balanceHistoryOperation, "to", "the date range must not exceed 366 days", nil)
	}
	rows, err := caller.Balances.FindMany(ctx,
		Balances.Where(Balances.AccountID.Eq(args.AccountID).And(Balances.AsOf.GTE(args.From), Balances.AsOf.LTE(args.To))),
		Balances.OrderBy(Balances.AsOf.Asc(), Balances.BalanceType.Asc()),
		Balances.Select(Balances.ID, Balances.BalanceType, Balances.Amount, Balances.Currency, Balances.AsOf),
		Balances.Take(balanceHistoryMaxRows+1),
	)
	if err != nil {
		return nil, err
	}
	if len(rows) > balanceHistoryMaxRows {
		return nil, golem.InputError(golem.ReasonInvalidValue, balanceHistoryOperation, "to", "the date range holds too many balances; use a shorter range", nil)
	}
	return rows, nil
}

const (
	visibleAccountLimit         = 500
	latestBalanceTypeLimit      = 100
	balanceHistoryMCPComplexity = 10000

	// accountListMCPComplexity covers 500 accounts with up to 100 balances
	// of four fields each, plus the account and bank connection fields.
	accountListMCPComplexity = 205000
)

// VisibleAccountArgs controls whether connections that can no longer be used are listed.
type VisibleAccountArgs struct {
	// IncludeInactive includes accounts of expired and revoked connections.
	IncludeInactive bool `golem:"graphql=includeInactive"`
}

// VisibleAccounts selects the caller's accounts by display name, using the
// effective standing of each account's bank connection.
func VisibleAccounts(ctx context.Context, caller *Caller[Principal], args VisibleAccountArgs) ([]golem.Row[Account], error) {
	rows, err := caller.Accounts.FindMany(ctx,
		Accounts.Where(golem.All[Account]()), Accounts.OrderBy(Accounts.ID.Asc()),
		Accounts.Select(Accounts.ID, Accounts.BankSessionID, Accounts.IBAN, Accounts.AccountType, Accounts.Currency),
	)
	if err != nil {
		return nil, err
	}
	if !args.IncludeInactive {
		standings, err := ConnectionStandings(ctx, caller)
		if err != nil {
			return nil, err
		}
		usable := make(map[golem.UUID]bool, len(standings))
		for _, standing := range standings {
			usable[standing.SessionID] = standing.State.Usable()
		}
		filtered := rows[:0]
		for _, row := range rows {
			id, err := selectedValue(row, Accounts.BankSessionID)
			if err != nil {
				return nil, err
			}
			if usable[id] {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	names, err := AccountNames(ctx, caller)
	if err != nil {
		return nil, err
	}
	type namedAccount struct {
		row  golem.Row[Account]
		name string
	}
	named := make([]namedAccount, 0, len(rows))
	for _, row := range rows {
		id, err := selectedValue(row, Accounts.ID)
		if err != nil {
			return nil, err
		}
		named = append(named, namedAccount{row: row, name: names[id].DisplayName})
	}
	slices.SortStableFunc(named, func(a, b namedAccount) int {
		return cmp.Compare(a.name, b.name)
	})
	for i, account := range named {
		rows[i] = account.row
	}
	return rows, nil
}

// LatestReportedBalances selects the newest stored row per account and balance
// type, omitting accounts whose balances are only filler.
func LatestReportedBalances(ctx context.Context, balances balanceReader, accountIDs []golem.UUID, filler map[golem.UUID]bool) (map[golem.UUID][]golem.Row[Balance], error) {
	result := make(map[golem.UUID][]golem.Row[Balance], len(accountIDs))
	ids := make([]golem.UUID, 0, len(accountIDs))
	for _, id := range accountIDs {
		result[id] = nil
		if !filler[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := balances.FindMany(ctx,
		Balances.Where(Balances.AccountID.In(ids...)),
		golem.Distinct(Balances.AccountID, Balances.BalanceType),
		Balances.OrderBy(Balances.AsOf.Desc(), Balances.BalanceType.Asc(), Balances.ID.Asc()),
		Balances.Select(Balances.ID, Balances.AccountID, Balances.BalanceType, Balances.Amount, Balances.Currency, Balances.AsOf),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id, err := selectedValue(row, Balances.AccountID)
		if err != nil {
			return nil, err
		}
		result[id] = append(result[id], row)
	}
	return result, nil
}

// LoadLatestReportedBalances loads newest balance rows for accounts already
// authorised by the GraphQL account field selection.
func LoadLatestReportedBalances(ctx context.Context, accountIDs []golem.UUID, args AccountBalanceArgs) (map[golem.UUID][]golem.Row[Balance], error) {
	filler, err := LoadAccountBalanceIsFiller(ctx, accountIDs, args)
	if err != nil {
		return nil, err
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	return LatestReportedBalances(ctx, system.Balances, accountIDs, filler)
}

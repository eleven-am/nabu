package store

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

const (
	accountPageSize    = 100
	balanceHistoryDays = 90
	balanceTracePoints = 16
)

type balanceReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[Balance]) ([]golem.Row[Balance], error)
}

type balanceGrouper interface {
	GroupBy(ctx context.Context, request golem.GroupRequest[Balance]) ([]golem.GroupRow[Balance], error)
}

type accountReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[Account]) ([]golem.Row[Account], error)
}

type ownAccount struct {
	id            golem.UUID
	bankSessionID golem.UUID
	accountType   string
	currency      string
	updatedAt     time.Time
	row           golem.Row[Account]
}

type currentBalance struct {
	amount   golem.Decimal
	currency string
	asOf     golem.Date
}

type balanceAccount struct {
	id       golem.UUID
	currency string
}

type holdingAccumulator struct {
	accounts int32
	missing  int32
	amounts  []golem.Decimal
	oldest   *golem.Date
}

// Holdings returns what the calling user holds per currency: the sum of the current
// balance of each account in a usable currency, the number of accounts, the number of
// accounts without a usable balance, and the oldest balance date. Accounts whose balances
// are only fillers count as without a balance. Currencies are ordered by the size of their
// total, empty totals last, then by code. It only reads, through the Principal caller.
func Holdings(ctx context.Context, caller *Caller[Principal], _ HoldingsArgs) ([]CurrencyHolding, error) {
	accounts, err := ownAccounts(ctx, caller)
	if err != nil {
		return nil, err
	}
	accountCurrencies := make(map[golem.UUID]string, len(accounts))
	for _, account := range accounts {
		if banking.IsUsableCurrency(account.currency) {
			accountCurrencies[account.id] = account.currency
		}
	}
	filler, err := FillerOnlyAccounts(ctx, caller, accountCurrencies)
	if err != nil {
		return nil, err
	}
	byCurrency := make(map[string]*holdingAccumulator)
	for _, account := range accounts {
		if !banking.IsUsableCurrency(account.currency) {
			continue
		}
		balance, found, err := currentBalanceOf(ctx, caller.Balances, filler, account.id, account.currency)
		if err != nil {
			return nil, err
		}
		accumulator := byCurrency[account.currency]
		if accumulator == nil {
			accumulator = &holdingAccumulator{}
			byCurrency[account.currency] = accumulator
		}
		accumulator.add(account, balance, found)
	}
	return holdingsOf(byCurrency)
}

func (accumulator *holdingAccumulator) add(account ownAccount, balance currentBalance, found bool) {
	accumulator.accounts++
	if !found || balance.currency != account.currency {
		accumulator.missing++
		return
	}
	accumulator.amounts = append(accumulator.amounts, balance.amount)
	if accumulator.oldest == nil || balance.asOf.String() < accumulator.oldest.String() {
		asOf := balance.asOf
		accumulator.oldest = &asOf
	}
}

func holdingsOf(byCurrency map[string]*holdingAccumulator) ([]CurrencyHolding, error) {
	ranked := make([]rankedHolding, 0, len(byCurrency))
	for currency, accumulator := range byCurrency {
		total, err := banking.SumAmounts(accumulator.amounts)
		if err != nil {
			return nil, err
		}
		magnitude, err := ratOf(total)
		if err != nil {
			return nil, err
		}
		ranked = append(ranked, rankedHolding{
			magnitude: magnitude.Abs(magnitude),
			holding: CurrencyHolding{
				Currency:               currency,
				Total:                  total,
				Accounts:               accumulator.accounts,
				AccountsWithoutBalance: accumulator.missing,
				OldestAsOf:             accumulator.oldest,
			},
		})
	}
	slices.SortFunc(ranked, compareHoldingRank)
	holdings := make([]CurrencyHolding, len(ranked))
	for i, entry := range ranked {
		holdings[i] = entry.holding
	}
	if len(holdings) > 0 {
		holdings[0].IsDefault = true
	}
	return holdings, nil
}

type rankedHolding struct {
	magnitude *big.Rat
	holding   CurrencyHolding
}

func compareHoldingRank(left, right rankedHolding) int {
	leftEmpty, rightEmpty := left.magnitude.Sign() == 0, right.magnitude.Sign() == 0
	if leftEmpty != rightEmpty {
		if leftEmpty {
			return 1
		}
		return -1
	}
	return cmp.Or(right.magnitude.Cmp(left.magnitude), cmp.Compare(left.holding.Currency, right.holding.Currency))
}

func ownAccounts(ctx context.Context, caller *Caller[Principal]) ([]ownAccount, error) {
	return readAllPages(
		accountPageSize,
		func(after []golem.ReadOption[Account]) ([]ownAccount, error) {
			page, err := caller.Accounts.FindMany(ctx, append([]golem.ReadOption[Account]{
				Accounts.OrderBy(Accounts.ID.Asc()),
				Accounts.Take(accountPageSize),
				Accounts.Select(Accounts.ID, Accounts.BankSessionID, Accounts.AccountType, Accounts.Currency, Accounts.UpdatedAt),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			accounts := make([]ownAccount, len(page))
			for i, row := range page {
				if accounts[i], err = ownAccountOf(row); err != nil {
					return nil, err
				}
			}
			return accounts, nil
		},
		func(account ownAccount) (golem.UUID, error) {
			return account.id, nil
		},
		Accounts.ByID.Value,
	)
}

func ownAccountOf(row golem.Row[Account]) (ownAccount, error) {
	id, idOK := golem.Value(row, Accounts.ID).Get()
	sessionID, sessionOK := golem.Value(row, Accounts.BankSessionID).Get()
	accountType, typeOK := golem.Value(row, Accounts.AccountType).Get()
	currency, currencyOK := golem.Value(row, Accounts.Currency).Get()
	updatedAt, updatedOK := golem.Value(row, Accounts.UpdatedAt).Get()
	if !idOK || !sessionOK || !typeOK || !currencyOK || !updatedOK {
		return ownAccount{}, errIncompleteRow
	}
	return ownAccount{id: id, bankSessionID: sessionID, accountType: accountType, currency: currency, updatedAt: updatedAt, row: row}, nil
}

// FillerOnlyAccounts tells, for each account in accountCurrencies (account ID to its
// currency), whether all of the account's stored balances in that currency are filler
// values rather than real ones. It only reads, through the Principal caller.
func FillerOnlyAccounts(ctx context.Context, caller *Caller[Principal], accountCurrencies map[golem.UUID]string) (map[golem.UUID]bool, error) {
	accounts := make([]balanceAccount, 0, len(accountCurrencies))
	accountIDs := make([]golem.UUID, 0, len(accountCurrencies))
	for id, currency := range accountCurrencies {
		accounts = append(accounts, balanceAccount{id: id, currency: currency})
		accountIDs = append(accountIDs, id)
	}
	return fillerOnlyAccounts(ctx, caller.Balances, Balances.AccountID.In(accountIDs...), accounts)
}

func currentBalanceOf(ctx context.Context, balances balanceReader, fillerOnly map[golem.UUID]bool, accountID golem.UUID, currency string) (currentBalance, bool, error) {
	if fillerOnly[accountID] {
		return currentBalance{}, false, nil
	}
	types := banking.BalanceTypesByPreference()
	rows, err := balances.FindMany(ctx,
		Balances.Where(golem.And(
			Balances.AccountID.Eq(accountID),
			Balances.Currency.Eq(currency),
			Balances.BalanceType.Compare(golem.DefaultComparison()).In(types...),
		)),
		Balances.OrderBy(Balances.AsOf.Desc()),
		Balances.Take(len(types)),
		balanceSelection(),
	)
	if err != nil {
		return currentBalance{}, false, err
	}
	byID, err := balanceValuesOf(rows)
	if err != nil {
		return currentBalance{}, false, err
	}
	preferred, found := banking.PreferredBalance(candidatesOf(byID))
	if !found {
		return currentBalance{}, false, nil
	}
	return byID[preferred.ID].value, true, nil
}

func balanceAccountsByOwner(ctx context.Context, accounts accountReader, accountIDs []golem.UUID) (map[golem.UUID][]balanceAccount, error) {
	rows, err := accounts.FindMany(ctx,
		Accounts.Where(Accounts.ID.In(accountIDs...)),
		Accounts.Take(len(accountIDs)),
		Accounts.Select(Accounts.ID, Accounts.UserID, Accounts.Currency),
	)
	if err != nil {
		return nil, err
	}
	byOwner := make(map[golem.UUID][]balanceAccount)
	for _, row := range rows {
		id, idOK := golem.Value(row, Accounts.ID).Get()
		ownerID, ownerOK := golem.Value(row, Accounts.UserID).Get()
		currency, currencyOK := golem.Value(row, Accounts.Currency).Get()
		if !idOK || !ownerOK || !currencyOK {
			return nil, errIncompleteRow
		}
		byOwner[ownerID] = append(byOwner[ownerID], balanceAccount{id: id, currency: currency})
	}
	return byOwner, nil
}

func balanceHistoriesOf(ctx context.Context, balances balanceReader, userID golem.UUID, accounts []balanceAccount, localNow time.Time) (map[golem.UUID][]golem.Row[Balance], error) {
	since, err := golem.DateFromTime(localNow.AddDate(0, 0, 1-balanceHistoryDays))
	if err != nil {
		return nil, err
	}
	accountIDs := make([]golem.UUID, len(accounts))
	for i, account := range accounts {
		accountIDs[i] = account.id
	}
	types := banking.BalanceTypesByPreference()
	rows, err := balances.FindMany(ctx,
		Balances.Where(golem.And(
			Balances.UserID.Eq(userID),
			Balances.AccountID.In(accountIDs...),
			Balances.AsOf.GTE(since),
			Balances.BalanceType.Compare(golem.DefaultComparison()).In(types...),
		)),
		Balances.OrderBy(Balances.AsOf.Asc()),
		Balances.Take(len(accountIDs)*len(types)*(balanceHistoryDays+1)),
		Balances.Select(Balances.ID, Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency),
	)
	if err != nil {
		return nil, err
	}
	byAccount, err := balanceValuesByAccount(rows)
	if err != nil {
		return nil, err
	}
	histories := make(map[golem.UUID][]golem.Row[Balance], len(accounts))
	for _, account := range accounts {
		byID := balanceValuesForCurrency(byAccount[account.id], account.currency)
		days := banking.PreferredBalancePerDay(candidatesOf(byID))
		history := make([]golem.Row[Balance], 0, len(days))
		for _, day := range days {
			history = append(history, byID[day.ID].row)
		}
		histories[account.id] = history
	}
	return histories, nil
}

func balanceValuesForCurrency(values map[golem.UUID]balanceValue, currency string) map[golem.UUID]balanceValue {
	matching := make(map[golem.UUID]balanceValue)
	for id, value := range values {
		if value.value.currency == currency {
			matching[id] = value
		}
	}
	return matching
}

func balanceValuesByAccount(rows []golem.Row[Balance]) (map[golem.UUID]map[golem.UUID]balanceValue, error) {
	byAccount := make(map[golem.UUID]map[golem.UUID]balanceValue)
	for _, row := range rows {
		accountID, ok := golem.Value(row, Balances.AccountID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		values, err := balanceValuesOf([]golem.Row[Balance]{row})
		if err != nil {
			return nil, err
		}
		if byAccount[accountID] == nil {
			byAccount[accountID] = make(map[golem.UUID]balanceValue)
		}
		for id, value := range values {
			byAccount[accountID][id] = value
		}
	}
	return byAccount, nil
}

type balanceValue struct {
	candidate banking.BalanceCandidate
	value     currentBalance
	row       golem.Row[Balance]
}

func balanceSelection() golem.ReadOption[Balance] {
	return Balances.Select(Balances.ID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency)
}

func balanceValuesOf(rows []golem.Row[Balance]) (map[golem.UUID]balanceValue, error) {
	byID := make(map[golem.UUID]balanceValue, len(rows))
	for _, row := range rows {
		id, idOK := golem.Value(row, Balances.ID).Get()
		balanceType, typeOK := golem.Value(row, Balances.BalanceType).Get()
		asOf, asOfOK := golem.Value(row, Balances.AsOf).Get()
		amount, amountOK := golem.Value(row, Balances.Amount).Get()
		currency, currencyOK := golem.Value(row, Balances.Currency).Get()
		if !idOK || !typeOK || !asOfOK || !amountOK || !currencyOK {
			return nil, errIncompleteRow
		}
		byID[id] = balanceValue{
			candidate: banking.BalanceCandidate{ID: id, Type: balanceType, AsOf: asOf},
			value:     currentBalance{amount: amount, currency: currency, asOf: asOf},
			row:       row,
		}
	}
	return byID, nil
}

func candidatesOf(byID map[golem.UUID]balanceValue) []banking.BalanceCandidate {
	candidates := make([]banking.BalanceCandidate, 0, len(byID))
	for _, balance := range byID {
		candidates = append(candidates, balance.candidate)
	}
	return candidates
}

// WatchOwnHoldingAccounts is the live-query scope for Holdings' accounts: all of the
// actor's accounts. It never fails.
func WatchOwnHoldingAccounts(_ context.Context, actor Actor, _ HoldingsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnHoldingBalances is the live-query scope for Holdings' balances: all of the
// actor's balances. It never fails.
func WatchOwnHoldingBalances(_ context.Context, actor Actor, _ HoldingsArgs) (golem.Predicate[Balance], error) {
	return Balances.UserID.Eq(actor.UserID), nil
}

func fillerOnlyAccounts(ctx context.Context, balances balanceGrouper, owned golem.Predicate[Balance], accounts []balanceAccount) (map[golem.UUID]bool, error) {
	filler := make(map[golem.UUID]bool, len(accounts))
	if len(accounts) == 0 {
		return filler, nil
	}
	rangesByAccount, err := balanceRangesOf(ctx, balances, owned, accounts)
	if err != nil {
		return nil, err
	}
	for _, account := range accounts {
		filler[account.id] = banking.OnlyFillerBalances(rangesByAccount[account.id])
	}
	return filler, nil
}

func balanceRangesOf(ctx context.Context, balances balanceGrouper, owned golem.Predicate[Balance], accounts []balanceAccount) (map[golem.UUID][]banking.BalanceRange, error) {
	inAccountCurrency := make([]golem.Predicate[Balance], len(accounts))
	for i, account := range accounts {
		inAccountCurrency[i] = golem.And(Balances.AccountID.Eq(account.id), Balances.Currency.Eq(account.currency))
	}
	types := banking.BalanceTypesByPreference()
	lowest, highest := Balances.Amount.Min(), Balances.Amount.Max()
	groups, err := balances.GroupBy(ctx, Balances.GroupBy(
		Balances.GroupWhere(golem.And(
			owned,
			golem.Or(inAccountCurrency...),
			Balances.BalanceType.Compare(golem.DefaultComparison()).In(types...),
		)),
		Balances.GroupDimensions(Balances.AccountID.Dimension(), Balances.BalanceType.Dimension()),
		Balances.GroupMeasures(lowest, highest),
		Balances.GroupTake(len(accounts)*len(types)),
	))
	if err != nil {
		return nil, err
	}
	ranges := make(map[golem.UUID][]banking.BalanceRange, len(accounts))
	for _, group := range groups {
		accountID, accountOK := golem.GroupValue(group, Balances.AccountID.Dimension()).Get()
		balanceType, typeOK := golem.GroupValue(group, Balances.BalanceType.Dimension()).Get()
		low, lowOK := golem.GroupValue(group, lowest).Get()
		high, highOK := golem.GroupValue(group, highest).Get()
		if !accountOK || !typeOK || !lowOK || !highOK {
			return nil, errIncompleteRow
		}
		ranges[accountID] = append(ranges[accountID], banking.BalanceRange{Type: balanceType, Lowest: low, Highest: high})
	}
	return ranges, nil
}

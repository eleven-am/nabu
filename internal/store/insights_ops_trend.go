package store

import (
	"context"
	"errors"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

const (
	messageInvalidTrendRange = "from must not be after to"
	messageInvalidTrendStep  = "step must be day, week or month"
	messageTrendRangeTooLong = "the range has more steps than the trend allows"

	maxTrendPoints     = 400
	maxTrendCurrencies = 12
)

func BalanceTrend(ctx context.Context, caller *Caller[Principal], args BalanceTrendArgs) ([]CurrencyBalanceTrend, error) {
	windows, err := trendWindowsOf(args)
	if err != nil {
		return nil, err
	}
	accounts, err := ownAccounts(ctx, caller)
	if err != nil {
		return nil, err
	}
	series, err := balanceSeriesOf(ctx, caller.Balances, accountsInScope(accounts, args.Account))
	if err != nil {
		return nil, err
	}
	trends, err := banking.BalanceTrends(series, windows)
	if err != nil {
		return nil, err
	}
	return currencyTrendsOf(trends), nil
}

func accountsInScope(accounts []ownAccount, scope golem.InputValue[golem.UUID]) []ownAccount {
	account, ofAccount := scope.Get()
	if !ofAccount {
		return accounts
	}
	return slices.DeleteFunc(accounts, func(candidate ownAccount) bool { return candidate.id != account })
}

func trendWindowsOf(args BalanceTrendArgs) ([]banking.TrendWindow, error) {
	step, err := trendStepOf(args.Step)
	if err != nil {
		return nil, err
	}
	windows, err := banking.TrendWindows(args.From, args.To, step, maxTrendPoints)
	switch {
	case errors.Is(err, banking.ErrTrendRangeReversed):
		return nil, golem.InputError(reasonInvalidPeriod, "balanceTrend", "from", messageInvalidTrendRange, err)
	case errors.Is(err, banking.ErrTrendTooLong):
		return nil, golem.InputError(reasonInvalidPeriod, "balanceTrend", "to", messageTrendRangeTooLong, err)
	}
	return windows, err
}

func trendStepOf(by FlowBucket) (banking.TrendStep, error) {
	switch by {
	case FlowBucketDay:
		return banking.TrendStepDay, nil
	case FlowBucketWeek:
		return banking.TrendStepWeek, nil
	case FlowBucketMonth:
		return banking.TrendStepMonth, nil
	}
	return "", golem.InputError(reasonInvalidPeriod, "balanceTrend", "step", messageInvalidTrendStep, nil)
}

func balanceSeriesOf(ctx context.Context, balances balanceReader, accounts []ownAccount) ([]banking.AccountBalanceSeries, error) {
	usable := make([]ownAccount, 0, len(accounts))
	for _, account := range accounts {
		if banking.IsUsableCurrency(account.currency) {
			usable = append(usable, account)
		}
	}
	daysByAccount, err := reconcilableBalancesOf(ctx, balances, usable)
	if err != nil {
		return nil, err
	}
	series := make([]banking.AccountBalanceSeries, 0, len(usable))
	for _, account := range usable {
		series = append(series, banking.AccountBalanceSeries{Currency: account.currency, Days: daysByAccount[account.id]})
	}
	return series, nil
}

func currencyTrendsOf(trends map[string][]banking.TrendPoint) []CurrencyBalanceTrend {
	currencies := make([]string, 0, len(trends))
	for currency := range trends {
		currencies = append(currencies, currency)
	}
	slices.Sort(currencies)
	currencies = currencies[:min(len(currencies), maxTrendCurrencies)]
	result := make([]CurrencyBalanceTrend, 0, len(currencies))
	for _, currency := range currencies {
		points := make([]BalanceTrendPoint, len(trends[currency]))
		for i, point := range trends[currency] {
			points[i] = BalanceTrendPoint{Date: point.Date, Total: point.Total}
		}
		result = append(result, CurrencyBalanceTrend{Currency: currency, Points: points})
	}
	return result
}

func WatchTrendBalances(_ context.Context, actor Actor, _ BalanceTrendArgs) (golem.Predicate[Balance], error) {
	return Balances.UserID.Eq(actor.UserID), nil
}

func WatchTrendAccounts(_ context.Context, actor Actor, _ BalanceTrendArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

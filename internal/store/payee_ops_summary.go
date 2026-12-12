package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	payeeSummaryOperation = "payeeSummary"
	payeeChartMonths      = 12
)

type PayeeSummaryArgs struct {
	PayeeKey string `golem:"graphql=payeeKey"`
}

type PayeeCurrencyFlow struct {
	Currency         string        `golem:"graphql=currency"`
	Count            int32         `golem:"graphql=count"`
	Paid             golem.Decimal `golem:"graphql=paid"`
	Received         golem.Decimal `golem:"graphql=received"`
	PaidThisYear     golem.Decimal `golem:"graphql=paidThisYear"`
	ReceivedThisYear golem.Decimal `golem:"graphql=receivedThisYear"`
}

type PayeeMonthFlow struct {
	Month    golem.Date    `golem:"graphql=month"`
	Currency string        `golem:"graphql=currency"`
	Paid     golem.Decimal `golem:"graphql=paid"`
	Received golem.Decimal `golem:"graphql=received"`
}

type PayeeSpan struct {
	Count int32      `golem:"graphql=count"`
	First golem.Date `golem:"graphql=first"`
	Last  golem.Date `golem:"graphql=last"`
}

type PayeeSummaryResult struct {
	Currencies  []PayeeCurrencyFlow `golem:"graphql=currencies"`
	ChartMonths []golem.Date        `golem:"graphql=chartMonths"`
	Months      []PayeeMonthFlow    `golem:"graphql=months"`
	Span        *PayeeSpan          `golem:"graphql=span"`
}

type payeeWindow struct {
	yearStart   golem.Date
	chartMonths []golem.Date
}

func PayeeSummary(ctx context.Context, caller *Caller[Principal], args PayeeSummaryArgs) (PayeeSummaryResult, error) {
	key, err := validatedPayeeKey(payeeSummaryOperation, "payeeKey", args.PayeeKey)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	today, err := viewerToday(ctx)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	window, err := payeeWindowOf(today)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	payee := golem.And(CountedEvents(), Events.PayeeKey.Eq(key))
	allTime, err := currencyFlowGroups(ctx, caller, payee, false)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	thisYear, err := currencyFlowGroups(ctx, caller, golem.And(payee, Events.Date.GTE(window.yearStart)), false)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	months, err := currencyFlowGroups(ctx, caller, golem.And(payee, Events.Date.GTE(window.chartMonths[0])), true)
	if err != nil {
		return PayeeSummaryResult{}, err
	}
	return PayeeSummaryResult{
		Currencies:  currencyFlowsOf(allTime, thisYear),
		ChartMonths: window.chartMonths,
		Months:      monthFlowsOf(months),
		Span:        payeeSpanOf(allTime),
	}, nil
}

func payeeWindowOf(today golem.Date) (payeeWindow, error) {
	yearStart, err := golem.NewDate(today.Year(), time.January, 1)
	if err != nil {
		return payeeWindow{}, err
	}
	months := make([]golem.Date, payeeChartMonths)
	for i := range months {
		start := time.Date(today.Year(), today.Month()-time.Month(payeeChartMonths-1-i), 1, 0, 0, 0, 0, time.UTC)
		if months[i], err = golem.DateFromTime(start); err != nil {
			return payeeWindow{}, err
		}
	}
	return payeeWindow{yearStart: yearStart, chartMonths: months}, nil
}

func currencyFlowsOf(allTime, thisYear []currencyFlowGroup) []PayeeCurrencyFlow {
	yearly := make(map[string]currencyFlowGroup, len(thisYear))
	for _, group := range thisYear {
		yearly[group.currency] = group
	}
	flows := make([]PayeeCurrencyFlow, len(allTime))
	for i, group := range allTime {
		year := yearly[group.currency]
		flows[i] = PayeeCurrencyFlow{
			Currency: group.currency, Count: group.count, Paid: group.paid, Received: group.received,
			PaidThisYear: year.paid, ReceivedThisYear: year.received,
		}
	}
	return flows
}

func monthFlowsOf(groups []currencyFlowGroup) []PayeeMonthFlow {
	flows := make([]PayeeMonthFlow, len(groups))
	for i, group := range groups {
		flows[i] = PayeeMonthFlow{Month: group.month, Currency: group.currency, Paid: group.paid, Received: group.received}
	}
	return flows
}

func payeeSpanOf(allTime []currencyFlowGroup) *PayeeSpan {
	span, spanned := flowSpanOf(allTime)
	if !spanned {
		return nil
	}
	return &PayeeSpan{Count: span.count, First: span.first, Last: span.last}
}

func WatchPayeeSummaryEvents(_ context.Context, actor Actor, args PayeeSummaryArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID).And(Events.PayeeKey.Eq(args.PayeeKey)), nil
}

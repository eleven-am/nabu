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

// PayeeSummaryArgs names the payee, by payee key, whose summary is requested.
type PayeeSummaryArgs struct {
	// PayeeKey identifies the payee whose totals should be summarised.
	PayeeKey string `golem:"graphql=payeeKey"`
}

// PayeeCurrencyFlow is a payee's counted payments in one currency: how many events, and the
// amounts paid and received over all time and since the start of the current year.
type PayeeCurrencyFlow struct {
	// Currency is the currency used for the amounts.
	Currency string `golem:"graphql=currency"`
	// Count counts the matching events in this currency.
	Count int32 `golem:"graphql=count"`
	// Paid is the all-time amount paid in this currency.
	Paid golem.Decimal `golem:"graphql=paid"`
	// Received is the all-time amount received in this currency.
	Received golem.Decimal `golem:"graphql=received"`
	// PaidThisYear is the amount paid so far this calendar year.
	PaidThisYear golem.Decimal `golem:"graphql=paidThisYear"`
	// ReceivedThisYear is the amount received so far this calendar year.
	ReceivedThisYear golem.Decimal `golem:"graphql=receivedThisYear"`
}

// PayeeMonthFlow is the amounts paid to and received from a payee in one currency in the
// month starting on Month.
type PayeeMonthFlow struct {
	// Month is the first date of the reporting month.
	Month golem.Date `golem:"graphql=month"`
	// Currency is the currency of the monthly flow.
	Currency string `golem:"graphql=currency"`
	// Paid is how much the user paid the payee that month.
	Paid golem.Decimal `golem:"graphql=paid"`
	// Received is how much the user received from the payee that month.
	Received golem.Decimal `golem:"graphql=received"`
}

// PayeeSpan is the number of a payee's counted events and the dates of the first and last.
type PayeeSpan struct {
	// Count counts the events used to determine the payee’s activity span.
	Count int32 `golem:"graphql=count"`
	// First is the earliest included transaction date, if any.
	First golem.Date `golem:"graphql=first"`
	// Last is the most recent included transaction date, if any.
	Last golem.Date `golem:"graphql=last"`
}

// PayeeSummaryResult is the summary of one payee: totals per currency, the twelve month
// starts the chart covers, the per-month flows inside that window, and the span of the
// payee's history, which is nil when there are no counted events.
type PayeeSummaryResult struct {
	// Currencies returns all-time and year-to-date totals by currency.
	Currencies []PayeeCurrencyFlow `golem:"graphql=currencies"`
	// ChartMonths lists the dates of the months shown in the chart.
	ChartMonths []golem.Date `golem:"graphql=chartMonths"`
	// Months lists the payee’s monthly money flows by currency.
	Months []PayeeMonthFlow `golem:"graphql=months"`
	// Span describes the range of dates covered by the payments.
	Span *PayeeSpan `golem:"graphql=span"`
}

type payeeWindow struct {
	yearStart   golem.Date
	chartMonths []golem.Date
}

// PayeeSummary totals the calling user's counted events with args.PayeeKey: per currency
// for all time and for the current year, and per month over the last twelve months ending
// with the current month in the viewer's time zone. An invalid payee key is refused. It
// only reads, through the Principal caller.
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

// WatchPayeeSummaryEvents is the live-query scope for PayeeSummary: the actor's events for
// args.PayeeKey. It never fails.
func WatchPayeeSummaryEvents(_ context.Context, actor Actor, args PayeeSummaryArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID).And(Events.PayeeKey.Eq(args.PayeeKey)), nil
}

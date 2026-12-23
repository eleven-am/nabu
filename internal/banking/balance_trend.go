package banking

import (
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// TrendStep is the width of one window in a balance trend: a day, a week or a month.
type TrendStep string

const (
	// TrendStepDay makes every window a single calendar day.
	TrendStepDay TrendStep = "day"
	// TrendStepWeek makes every window seven days long, counted from the start of the range.
	TrendStepWeek TrendStep = "week"
	// TrendStepMonth makes every window run from its start to the end of that calendar month.
	TrendStepMonth TrendStep = "month"
)

var (
	// ErrTrendTooLong is returned when a range needs more windows than the caller allows.
	ErrTrendTooLong = errors.New("trend range has more steps than allowed")
	// ErrTrendRangeReversed is returned when the range ends before it starts.
	ErrTrendRangeReversed = errors.New("trend range ends before it starts")
	// ErrTrendStepUnknown is returned when the step is not one of the TrendStep values.
	ErrTrendStepUnknown = errors.New("trend step is not day, week or month")
)

// AccountBalanceSeries is the end-of-day balance history of one account.
// Days must be sorted by date, oldest first, with one balance per day.
type AccountBalanceSeries struct {
	Currency string
	Days     []DailyBalance
}

// TrendPoint is the total balance of one currency at the start date of a trend window.
type TrendPoint struct {
	Date  golem.Date
	Total golem.Decimal
}

// TrendWindow is an inclusive span of days that becomes one point in a trend.
type TrendWindow struct {
	Start golem.Date
	End   golem.Date
}

// TrendWindows splits the inclusive range from..to into consecutive windows of the given
// step. The first window starts on from and the last one is cut short at to.
// It returns ErrTrendRangeReversed when to is before from, ErrTrendStepUnknown for an
// unrecognised step, ErrTrendTooLong when more than limit windows would be needed, and
// the conversion error if a window boundary is not a valid date.
func TrendWindows(from, to golem.Date, step TrendStep, limit int) ([]TrendWindow, error) {
	first, last := calendarDay(from), calendarDay(to)
	if last.Before(first) {
		return nil, ErrTrendRangeReversed
	}
	var windows []TrendWindow
	for start := first; !start.After(last); {
		next, err := nextTrendStart(start, step)
		if err != nil {
			return nil, err
		}
		if len(windows) == limit {
			return nil, ErrTrendTooLong
		}
		end := next.AddDate(0, 0, -1)
		if end.After(last) {
			end = last
		}
		window, err := trendWindowOf(start, end)
		if err != nil {
			return nil, err
		}
		windows = append(windows, window)
		start = next
	}
	return windows, nil
}

// nextTrendStart returns the first day of the window after the one starting at start.
func nextTrendStart(start time.Time, step TrendStep) (time.Time, error) {
	switch step {
	case TrendStepDay:
		return start.AddDate(0, 0, 1), nil
	case TrendStepWeek:
		return start.AddDate(0, 0, 7), nil
	case TrendStepMonth:
		return time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, time.UTC), nil
	}
	return time.Time{}, ErrTrendStepUnknown
}

func trendWindowOf(start, end time.Time) (TrendWindow, error) {
	first, err := golem.DateFromTime(start)
	if err != nil {
		return TrendWindow{}, err
	}
	last, err := golem.DateFromTime(end)
	if err != nil {
		return TrendWindow{}, err
	}
	return TrendWindow{Start: first, End: last}, nil
}

func calendarDay(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

// BalanceTrends totals account balances per currency for each window. For every window it
// takes each account's latest balance on or before the window's end date, so a balance
// carries forward across days without data, and skips accounts with no balance yet.
// Each total is reported at the window's start date and a currency gets a point only in
// windows where at least one account contributes. Series must be sorted by date.
// It returns an error if a sum is not representable.
func BalanceTrends(accounts []AccountBalanceSeries, windows []TrendWindow) (map[string][]TrendPoint, error) {
	cursors := make([]int, len(accounts))
	for i := range cursors {
		cursors[i] = -1
	}
	trends := make(map[string][]TrendPoint)
	for _, window := range windows {
		amountsByCurrency := make(map[string][]golem.Decimal)
		for i, account := range accounts {
			cursors[i] = lastKnownDay(account.Days, cursors[i], window.End)
			if cursors[i] >= 0 {
				amountsByCurrency[account.Currency] = append(amountsByCurrency[account.Currency], account.Days[cursors[i]].Amount)
			}
		}
		for currency, amounts := range amountsByCurrency {
			total, err := SumAmounts(amounts)
			if err != nil {
				return nil, err
			}
			trends[currency] = append(trends[currency], TrendPoint{Date: window.Start, Total: total})
		}
	}
	return trends, nil
}

// lastKnownDay advances current to the last entry of days dated on or before day and returns
// its index, or -1 when none is. current is the index found for an earlier, smaller day.
func lastKnownDay(days []DailyBalance, current int, day golem.Date) int {
	for current+1 < len(days) && days[current+1].Date.String() <= day.String() {
		current++
	}
	return current
}

package banking

import (
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type TrendStep string

const (
	TrendStepDay   TrendStep = "day"
	TrendStepWeek  TrendStep = "week"
	TrendStepMonth TrendStep = "month"
)

var (
	ErrTrendTooLong       = errors.New("trend range has more steps than allowed")
	ErrTrendRangeReversed = errors.New("trend range ends before it starts")
	ErrTrendStepUnknown   = errors.New("trend step is not day, week or month")
)

type AccountBalanceSeries struct {
	Currency string
	Days     []DailyBalance
}

type TrendPoint struct {
	Date  golem.Date
	Total golem.Decimal
}

type TrendWindow struct {
	Start golem.Date
	End   golem.Date
}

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

func lastKnownDay(days []DailyBalance, current int, day golem.Date) int {
	for current+1 < len(days) && days[current+1].Date.String() <= day.String() {
		current++
	}
	return current
}

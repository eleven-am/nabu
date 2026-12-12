package banking

import (
	"errors"
	"testing"
)

func series(t *testing.T, currency string, days ...string) AccountBalanceSeries {
	t.Helper()
	balances := make([]DailyBalance, 0, len(days)/2)
	for i := 0; i < len(days); i += 2 {
		balances = append(balances, DailyBalance{Date: mustDate(days[i]), Amount: amount(t, days[i+1])})
	}
	return AccountBalanceSeries{Currency: currency, Days: balances}
}

func trendTotals(points []TrendPoint) map[string]string {
	totals := make(map[string]string, len(points))
	for _, point := range points {
		totals[point.Date.String()] = point.Total.String()
	}
	return totals
}

func trendOf(t *testing.T, accounts []AccountBalanceSeries, currency string, from, to string, step TrendStep) []TrendPoint {
	t.Helper()
	windows, err := TrendWindows(mustDate(from), mustDate(to), step, 400)
	if err != nil {
		t.Fatalf("TrendWindows: %v", err)
	}
	trends, err := BalanceTrends(accounts, windows)
	if err != nil {
		t.Fatalf("BalanceTrends: %v", err)
	}
	return trends[currency]
}

func TestBalanceTrendCarriesTheLastKnownBalanceAcrossMissingDays(t *testing.T) {
	account := series(t, "EUR", "2026-09-07", "100", "2026-09-10", "150")

	points := trendOf(t, []AccountBalanceSeries{account}, "EUR", "2026-09-07", "2026-09-11", TrendStepDay)

	want := map[string]string{"2026-09-07": "100", "2026-09-08": "100", "2026-09-09": "100", "2026-09-10": "150", "2026-09-11": "150"}
	if got := trendTotals(points); len(got) != len(want) || got["2026-09-09"] != "100" || got["2026-09-11"] != "150" {
		t.Fatalf("trend = %v, want %v", got, want)
	}
}

func TestBalanceTrendCarriesABalanceFromBeforeTheWindowIntoIt(t *testing.T) {
	account := series(t, "EUR", "2026-01-01", "80")

	points := trendOf(t, []AccountBalanceSeries{account}, "EUR", "2026-09-07", "2026-09-08", TrendStepDay)

	if got := trendTotals(points); len(got) != 2 || got["2026-09-07"] != "80" {
		t.Fatalf("trend = %v, want the pre-window balance 80 on both days", got)
	}
}

func TestBalanceTrendCountsAnAccountOnlyFromItsFirstKnownDay(t *testing.T) {
	opened := series(t, "EUR", "2026-09-09", "500")
	existing := series(t, "EUR", "2026-09-07", "100")

	points := trendOf(t, []AccountBalanceSeries{existing, opened}, "EUR", "2026-09-07", "2026-09-10", TrendStepDay)

	got := trendTotals(points)
	if got["2026-09-07"] != "100" || got["2026-09-08"] != "100" || got["2026-09-09"] != "600" || got["2026-09-10"] != "600" {
		t.Fatalf("trend = %v, want 100,100 before the second account opens and 600,600 after", got)
	}
}

func TestBalanceTrendOmitsDaysBeforeAnyAccountHasABalance(t *testing.T) {
	account := series(t, "EUR", "2026-09-09", "500")

	points := trendOf(t, []AccountBalanceSeries{account}, "EUR", "2026-09-07", "2026-09-10", TrendStepDay)

	if len(points) != 2 || points[0].Date.String() != "2026-09-09" {
		t.Fatalf("trend = %v, want only 2026-09-09 and 2026-09-10", trendTotals(points))
	}
}

func TestBalanceTrendNeverSumsDifferentCurrencies(t *testing.T) {
	euros := series(t, "EUR", "2026-09-07", "100")
	more := series(t, "EUR", "2026-09-07", "50.50")
	dollars := series(t, "USD", "2026-09-07", "7")
	windows, err := TrendWindows(mustDate("2026-09-07"), mustDate("2026-09-07"), TrendStepDay, 400)
	if err != nil {
		t.Fatalf("TrendWindows: %v", err)
	}

	trends, err := BalanceTrends([]AccountBalanceSeries{euros, dollars, more}, windows)
	if err != nil {
		t.Fatalf("BalanceTrends: %v", err)
	}

	if len(trends) != 2 || trendTotals(trends["EUR"])["2026-09-07"] != "150.5" || trendTotals(trends["USD"])["2026-09-07"] != "7" {
		t.Fatalf("trends = EUR %v USD %v, want 150.5 and 7 kept apart", trendTotals(trends["EUR"]), trendTotals(trends["USD"]))
	}
}

func windowDates(windows []TrendWindow) []string {
	dates := make([]string, len(windows))
	for i, window := range windows {
		dates[i] = window.Start.String() + ".." + window.End.String()
	}
	return dates
}

func TestTrendWindowsStepByDayWeekAndCalendarMonth(t *testing.T) {
	tests := []struct {
		name     string
		from, to string
		step     TrendStep
		want     []string
	}{
		{"days", "2026-02-27", "2026-03-01", TrendStepDay, []string{"2026-02-27..2026-02-27", "2026-02-28..2026-02-28", "2026-03-01..2026-03-01"}},
		{"weeks end on the range end", "2026-01-01", "2026-01-17", TrendStepWeek, []string{"2026-01-01..2026-01-07", "2026-01-08..2026-01-14", "2026-01-15..2026-01-17"}},
		{"months follow the calendar", "2026-01-15", "2026-03-10", TrendStepMonth, []string{"2026-01-15..2026-01-31", "2026-02-01..2026-02-28", "2026-03-01..2026-03-10"}},
	}
	for _, tt := range tests {
		windows, err := TrendWindows(mustDate(tt.from), mustDate(tt.to), tt.step, 400)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		got := windowDates(windows)
		if len(got) != len(tt.want) {
			t.Fatalf("%s: windows = %v, want %v", tt.name, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Fatalf("%s: windows = %v, want %v", tt.name, got, tt.want)
			}
		}
	}
}

func TestTrendWindowsRefuseARangeBeyondTheLimitAndAReversedRange(t *testing.T) {
	if _, err := TrendWindows(mustDate("2026-01-01"), mustDate("2026-01-10"), TrendStepDay, 9); !errors.Is(err, ErrTrendTooLong) {
		t.Fatalf("ten days with limit 9: err = %v, want ErrTrendTooLong", err)
	}
	if _, err := TrendWindows(mustDate("2026-01-10"), mustDate("2026-01-09"), TrendStepDay, 400); !errors.Is(err, ErrTrendRangeReversed) {
		t.Fatalf("reversed range: err = %v, want ErrTrendRangeReversed", err)
	}
}

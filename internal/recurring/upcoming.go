package recurring

import "github.com/eleven-am/golem/go/golem"

// UpcomingWindowDays is the default look-ahead, in days, for upcoming bills.
const UpcomingWindowDays = 14

// Bill is an expected future payment: its date and amount.
type Bill struct {
	On     golem.Date
	Amount golem.Decimal
}

// DueWithin reports whether the date is today or later and before today plus
// windowDays (the window excludes its last day).
func DueWithin(on, today golem.Date, windowDays int) bool {
	return !isBefore(on, today) && dayNumber(on) < dayNumber(today)+int64(windowDays)
}

// DueThisMonth reports whether the next expected payment falls in today's month
// or has already passed. It fails for an unknown frequency.
func DueThisMonth(lastSeen golem.Date, frequency Frequency, today golem.Date) (bool, error) {
	next, err := NextExpected(lastSeen, frequency)
	if err != nil {
		return false, err
	}
	return sameMonth(next, today) || isBefore(next, today), nil
}

// PaidThisMonth reports whether the last payment was in today's month.
func PaidThisMonth(lastSeen, today golem.Date) bool {
	return sameMonth(lastSeen, today)
}

// sameMonth reports whether both dates are in the same calendar month and year.
func sameMonth(a, b golem.Date) bool {
	return a.Year() == b.Year() && a.Month() == b.Month()
}

// Upcoming lists the bills expected for the series from today until windowDays
// ahead, each at the series price. Only a series whose standing is Due has any;
// Late and Ended series return nothing, and an unknown frequency is an error.
// Expected dates already past are folded into a single bill dated today, listed
// first, whatever the number skipped.
func Upcoming(series Series, today golem.Date, windowDays int) ([]Bill, error) {
	if _, err := scheduleOf(series.Frequency); err != nil {
		return nil, err
	}
	if StandingOf(series.LastSeen, series.Frequency, today) != Due {
		return nil, nil
	}
	var bills []Bill
	overdue := false
	for periods := 1; ; periods++ {
		on, err := occurrenceAfter(series.LastSeen, series.Frequency, periods)
		if err != nil {
			return nil, err
		}
		if isBefore(on, today) {
			overdue = true
			continue
		}
		if !DueWithin(on, today, windowDays) {
			if overdue {
				bills = append([]Bill{{On: today, Amount: series.Price}}, bills...)
			}
			return bills, nil
		}
		bills = append(bills, Bill{On: on, Amount: series.Price})
	}
}

// isBefore reports whether a is an earlier day than b.
func isBefore(a, b golem.Date) bool {
	return dayNumber(a) < dayNumber(b)
}

package banking

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

var earliestDate = firstOfMonth(1, time.January)

// BookingWeek returns the Monday of the week containing date, which is how bookings are
// grouped by week. Dates whose Monday falls before the earliest representable date
// return that earliest date.
func BookingWeek(date golem.Date) golem.Date {
	day := dateStart(date)
	daysSinceMonday := (int(day.Weekday()) + 6) % 7
	return dateOrEarliest(day.AddDate(0, 0, -daysSinceMonday))
}

// BookingMonth returns the first day of the month containing date, which is how bookings
// are grouped by month.
func BookingMonth(date golem.Date) golem.Date {
	return firstOfMonth(date.Year(), date.Month())
}

func dateStart(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

// dateOrEarliest converts day to a date, falling back to the earliest representable date
// when it is out of range.
func dateOrEarliest(day time.Time) golem.Date {
	date, err := golem.DateFromTime(day)
	if err != nil {
		return earliestDate
	}
	return date
}

// firstOfMonth returns the first day of the given month. It panics when the year is not
// representable, so callers pass years taken from valid dates.
func firstOfMonth(year int, month time.Month) golem.Date {
	date, err := golem.NewDate(year, month, 1)
	if err != nil {
		panic(err)
	}
	return date
}

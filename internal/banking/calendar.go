package banking

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

var earliestDate = firstOfMonth(1, time.January)

func BookingWeek(date golem.Date) golem.Date {
	day := dateStart(date)
	daysSinceMonday := (int(day.Weekday()) + 6) % 7
	return dateOrEarliest(day.AddDate(0, 0, -daysSinceMonday))
}

func BookingMonth(date golem.Date) golem.Date {
	return firstOfMonth(date.Year(), date.Month())
}

func dateStart(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

func dateOrEarliest(day time.Time) golem.Date {
	date, err := golem.DateFromTime(day)
	if err != nil {
		return earliestDate
	}
	return date
}

func firstOfMonth(year int, month time.Month) golem.Date {
	date, err := golem.NewDate(year, month, 1)
	if err != nil {
		panic(err)
	}
	return date
}

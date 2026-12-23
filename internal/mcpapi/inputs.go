package mcpapi

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	maxRangeDays    = 366
	hoursPerDay     = 24
	rangeTooLongMsg = "the date range must not exceed 366 days"
)

type dayRange struct {
	from golem.Date
	to   golem.Date
}

func parseDayRange(tool, from, to string) (dayRange, error) {
	first, err := parseDay(tool, "from", from)
	if err != nil {
		return dayRange{}, err
	}
	last, err := parseDay(tool, "to", to)
	if err != nil {
		return dayRange{}, err
	}
	if daysBetween(first, last) < 0 {
		return dayRange{}, invalidInput(tool, "to", "to must not be before from")
	}
	return dayRange{from: first, to: last}, nil
}

func parseBoundedDayRange(tool, from, to string) (dayRange, error) {
	days, err := parseDayRange(tool, from, to)
	if err != nil {
		return dayRange{}, err
	}
	if daysBetween(days.from, days.to)+1 > maxRangeDays {
		return dayRange{}, invalidInput(tool, "to", rangeTooLongMsg)
	}
	return days, nil
}

func parseDay(tool, field, value string) (golem.Date, error) {
	day, err := golem.ParseDate(value)
	if err != nil {
		return golem.Date{}, invalidInput(tool, field, field+" must be a date formatted YYYY-MM-DD")
	}
	return day, nil
}

func daysBetween(first, last golem.Date) int {
	return int(midnight(last).Sub(midnight(first)).Hours() / hoursPerDay)
}

func midnight(day golem.Date) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
}

func parseID(tool, field, value string) (golem.UUID, error) {
	id, err := golem.ParseUUID(value)
	if err != nil {
		return golem.UUID{}, invalidInput(tool, field, field+" must be a UUID")
	}
	return id, nil
}

func parseAmount(tool, field, value string) (golem.Decimal, error) {
	amount, err := golem.ParseDecimal(value)
	if err != nil {
		return golem.Decimal{}, invalidInput(tool, field, field+" must be a decimal number such as 12.50")
	}
	return amount, nil
}

func boundedLimit(tool string, requested, fallback, ceiling int) (int, error) {
	switch {
	case requested == 0:
		return fallback, nil
	case requested < 0 || requested > ceiling:
		return 0, invalidInput(tool, "limit", "limit is outside the allowed range")
	}
	return requested, nil
}

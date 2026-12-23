package recurring

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// hoursPerDay converts Unix seconds to whole day numbers.
const hoursPerDay = 24

// NextExpected returns the date the payment after lastSeen is expected: one
// period later (1, 3 or 12 months by frequency), keeping the day of the month
// and clamping to the last day of a shorter month. It fails for an unknown frequency.
func NextExpected(lastSeen golem.Date, frequency Frequency) (golem.Date, error) {
	return occurrenceAfter(lastSeen, frequency, 1)
}

// occurrenceAfter returns the date the given number of periods after lastSeen,
// by the same month arithmetic as NextExpected. It fails for an unknown frequency.
func occurrenceAfter(lastSeen golem.Date, frequency Frequency, periods int) (golem.Date, error) {
	rule, err := scheduleOf(frequency)
	if err != nil {
		return golem.Date{}, err
	}
	return golem.DateFromTime(monthsLater(lastSeen, rule.months*periods))
}

// monthsLater adds whole months to a date, keeping its day of the month and
// clamping to the last day of the target month (31 January plus one month is the
// last day of February). Negative months move backward.
func monthsLater(date golem.Date, months int) time.Time {
	target := time.Date(date.Year(), date.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	lastDay := target.AddDate(0, 1, -1).Day()
	return time.Date(target.Year(), target.Month(), min(date.Day(), lastDay), 0, 0, 0, 0, time.UTC)
}

// dayNumber returns the number of days since 1970-01-01 for a date. Differences
// between day numbers are the day gaps every window in this package is measured in.
func dayNumber(date golem.Date) int64 {
	return dayOfTime(time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC))
}

// dayOfTime returns the number of days since 1970-01-01 for a UTC instant.
func dayOfTime(at time.Time) int64 {
	return at.Unix() / (hoursPerDay * 3600)
}

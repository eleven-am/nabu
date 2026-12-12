package recurring

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const hoursPerDay = 24

func NextExpected(lastSeen golem.Date, frequency Frequency) (golem.Date, error) {
	return occurrenceAfter(lastSeen, frequency, 1)
}

func occurrenceAfter(lastSeen golem.Date, frequency Frequency, periods int) (golem.Date, error) {
	rule, err := scheduleOf(frequency)
	if err != nil {
		return golem.Date{}, err
	}
	return golem.DateFromTime(monthsLater(lastSeen, rule.months*periods))
}

func monthsLater(date golem.Date, months int) time.Time {
	target := time.Date(date.Year(), date.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	lastDay := target.AddDate(0, 1, -1).Day()
	return time.Date(target.Year(), target.Month(), min(date.Day(), lastDay), 0, 0, 0, 0, time.UTC)
}

func dayNumber(date golem.Date) int64 {
	return dayOfTime(time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC))
}

func dayOfTime(at time.Time) int64 {
	return at.Unix() / (hoursPerDay * 3600)
}

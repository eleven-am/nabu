package recurring

import "github.com/eleven-am/golem/go/golem"

const UpcomingWindowDays = 14

type Bill struct {
	On     golem.Date
	Amount golem.Decimal
}

func DueWithin(on, today golem.Date, windowDays int) bool {
	return !isBefore(on, today) && dayNumber(on) < dayNumber(today)+int64(windowDays)
}

func DueThisMonth(lastSeen golem.Date, frequency Frequency, today golem.Date) (bool, error) {
	next, err := NextExpected(lastSeen, frequency)
	if err != nil {
		return false, err
	}
	return sameMonth(next, today) || isBefore(next, today), nil
}

func PaidThisMonth(lastSeen, today golem.Date) bool {
	return sameMonth(lastSeen, today)
}

func sameMonth(a, b golem.Date) bool {
	return a.Year() == b.Year() && a.Month() == b.Month()
}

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

func isBefore(a, b golem.Date) bool {
	return dayNumber(a) < dayNumber(b)
}

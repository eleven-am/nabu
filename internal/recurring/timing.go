package recurring

import "github.com/eleven-am/golem/go/golem"

type Timing string

const (
	TimingUpcoming Timing = "upcoming"
	TimingAwaiting Timing = "awaiting"
	TimingOverdue  Timing = "overdue"
	TimingPaid     Timing = "paid"
	TimingEnded    Timing = "ended"
)

const priceChangeRecentDays = 90

func TimingOf(lastSeen golem.Date, frequency Frequency, today golem.Date) (Timing, error) {
	switch StandingOf(lastSeen, frequency, today) {
	case Ended:
		return TimingEnded, nil
	case Late:
		return TimingOverdue, nil
	}
	due, err := DueThisMonth(lastSeen, frequency, today)
	if err != nil {
		return "", err
	}
	if PaidThisMonth(lastSeen, today) && !due {
		return TimingPaid, nil
	}
	next, err := NextExpected(lastSeen, frequency)
	if err != nil {
		return "", err
	}
	if isBefore(next, today) {
		return TimingAwaiting, nil
	}
	return TimingUpcoming, nil
}

func PriceChangeRecent(changedOn, today golem.Date) bool {
	return dayNumber(today)-dayNumber(changedOn) <= priceChangeRecentDays
}

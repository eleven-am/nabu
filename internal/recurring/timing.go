package recurring

import "github.com/eleven-am/golem/go/golem"

// Timing is where a series stands in the current month, for display.
type Timing string

const (
	// TimingUpcoming means the next payment is not yet expected.
	TimingUpcoming Timing = "upcoming"
	// TimingAwaiting means the expected date has passed but the series is still within its regular gap.
	TimingAwaiting Timing = "awaiting"
	// TimingOverdue means the series is Late.
	TimingOverdue Timing = "overdue"
	// TimingPaid means the series was paid this month and nothing more is due this month.
	TimingPaid Timing = "paid"
	// TimingEnded means the series is Ended.
	TimingEnded Timing = "ended"
)

// priceChangeRecentDays is how many days a price change counts as recent.
const priceChangeRecentDays = 90

// TimingOf places a series in time as of today. Ended and Late standings map to
// TimingEnded and TimingOverdue. Otherwise it is TimingPaid when the last payment
// was this month and nothing more is due this month; TimingAwaiting when the next
// expected date is already before today; and TimingUpcoming in the remaining case.
// It fails for an unknown frequency.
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

// PriceChangeRecent reports whether the price changed no more than 90 days before today.
func PriceChangeRecent(changedOn, today golem.Date) bool {
	return dayNumber(today)-dayNumber(changedOn) <= priceChangeRecentDays
}

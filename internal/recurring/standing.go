package recurring

import "github.com/eleven-am/golem/go/golem"

// Standing says whether a series is still current, behind, or over.
type Standing string

const (
	// Due means the last payment is recent enough that the series is on schedule.
	Due Standing = "due"
	// Late means a payment is overdue but the series has not been given up on.
	Late Standing = "late"
	// Ended means so long has passed since the last payment that the series no longer counts.
	Ended Standing = "ended"
)

// StandingOf classifies a series by the days since its last payment. Within the
// regular maximum gap (monthly 35, quarterly 97, yearly 396 days) it is Due;
// past that but within the missed-payment maximum (monthly 70, quarterly 194) it
// is Late; beyond that, or for an unknown frequency, it is Ended. Yearly series
// have no Late stage.
func StandingOf(lastSeen golem.Date, frequency Frequency, today golem.Date) Standing {
	rule, err := scheduleOf(frequency)
	if err != nil {
		return Ended
	}
	elapsed := dayNumber(today) - dayNumber(lastSeen)
	switch {
	case elapsed <= rule.regular.longest:
		return Due
	case elapsed <= rule.lateUntil():
		return Late
	default:
		return Ended
	}
}

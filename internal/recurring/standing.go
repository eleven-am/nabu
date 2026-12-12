package recurring

import "github.com/eleven-am/golem/go/golem"

type Standing string

const (
	Due   Standing = "due"
	Late  Standing = "late"
	Ended Standing = "ended"
)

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

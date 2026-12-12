package recurring

import (
	"fmt"

	"github.com/eleven-am/golem/go/golem"
)

type window struct {
	shortest int64
	longest  int64
}

func (w window) holds(gap int64) bool {
	return w.longest > 0 && gap >= w.shortest && gap <= w.longest
}

type schedule struct {
	frequency   Frequency
	months      int
	regular     window
	missed      window
	anniversary window
	minPayments int
	exactOnly   bool
}

var schedules = []schedule{
	{frequency: Monthly, months: 1, regular: window{shortest: 27, longest: 35}, missed: window{shortest: 36, longest: 70}, minPayments: 3},
	{frequency: Quarterly, months: 3, regular: window{shortest: 85, longest: 97}, missed: window{shortest: 98, longest: 194}, minPayments: 3},
	{frequency: Yearly, months: 12, regular: window{shortest: 335, longest: 396}, anniversary: window{shortest: 358, longest: 372}, minPayments: 2, exactOnly: true},
}

func scheduleOf(frequency Frequency) (schedule, error) {
	for _, rule := range schedules {
		if rule.frequency == frequency {
			return rule, nil
		}
	}
	return schedule{}, fmt.Errorf("unknown recurring frequency %q", frequency)
}

func (s schedule) pairHolds(gap int64) bool {
	return s.anniversary.longest == 0 || s.anniversary.holds(gap)
}

func (s schedule) nearPrice(price, amount golem.Decimal) bool {
	return !s.exactOnly && SameAmountBand(price, amount)
}

func (s schedule) matchesPrice(price, amount golem.Decimal) bool {
	return compareAmounts(price, amount) == 0 || s.nearPrice(price, amount)
}

func (s schedule) lateUntil() int64 {
	if s.missed.longest > 0 {
		return s.missed.longest
	}
	return s.regular.longest
}

func (s schedule) following() window {
	return window{shortest: s.regular.shortest, longest: s.lateUntil()}
}

func (s schedule) expectedDay(from golem.Date, periods int) int64 {
	return dayOfTime(monthsLater(from, s.months*periods))
}

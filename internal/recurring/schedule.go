package recurring

import (
	"fmt"

	"github.com/eleven-am/golem/go/golem"
)

// window is an inclusive range of day gaps. A zero longest means the window is not defined.
type window struct {
	shortest int64
	longest  int64
}

// holds reports whether the gap in days is inside the window.
func (w window) holds(gap int64) bool {
	return w.longest > 0 && gap >= w.shortest && gap <= w.longest
}

// schedule holds the timing rules of one frequency. regular is the gap between
// consecutive payments; missed is the gap when exactly one payment was skipped;
// anniversary is the tighter gap required of a two-payment series; minPayments is
// how many payments in a row make a series; exactOnly forbids near-price matching.
type schedule struct {
	frequency   Frequency
	months      int
	regular     window
	missed      window
	anniversary window
	minPayments int
	exactOnly   bool
}

// schedules lists the supported frequencies in the order detection tries them.
// Monthly: regular 27 to 35 days, one missed payment 36 to 70, 3 payments.
// Quarterly: regular 85 to 97 days, one missed payment 98 to 194, 3 payments.
// Yearly: regular 335 to 396 days, no missed window, two payments 358 to 372
// days apart, 2 payments, exact prices only.
var schedules = []schedule{
	{frequency: Monthly, months: 1, regular: window{shortest: 27, longest: 35}, missed: window{shortest: 36, longest: 70}, minPayments: 3},
	{frequency: Quarterly, months: 3, regular: window{shortest: 85, longest: 97}, missed: window{shortest: 98, longest: 194}, minPayments: 3},
	{frequency: Yearly, months: 12, regular: window{shortest: 335, longest: 396}, anniversary: window{shortest: 358, longest: 372}, minPayments: 2, exactOnly: true},
}

// scheduleOf returns the rules for a frequency, failing for an unknown one.
func scheduleOf(frequency Frequency) (schedule, error) {
	for _, rule := range schedules {
		if rule.frequency == frequency {
			return rule, nil
		}
	}
	return schedule{}, fmt.Errorf("unknown recurring frequency %q", frequency)
}

// pairHolds reports whether the gap fits the two-payment rule; schedules without an anniversary window always pass.
func (s schedule) pairHolds(gap int64) bool {
	return s.anniversary.longest == 0 || s.anniversary.holds(gap)
}

// nearPrice reports whether the amount is within 10 percent of the price, unless the schedule only accepts exact prices.
func (s schedule) nearPrice(price, amount golem.Decimal) bool {
	return !s.exactOnly && SameAmountBand(price, amount)
}

// matchesPrice reports whether the amount equals the price or, where allowed, is near it.
func (s schedule) matchesPrice(price, amount golem.Decimal) bool {
	return compareAmounts(price, amount) == 0 || s.nearPrice(price, amount)
}

// lateUntil returns the largest gap in days after which a series is still
// considered late rather than ended: the missed window's end, or the regular
// window's end for a schedule without one.
func (s schedule) lateUntil() int64 {
	if s.missed.longest > 0 {
		return s.missed.longest
	}
	return s.regular.longest
}

// following returns the gap range in which a payment can still follow the
// previous one: from the regular minimum to the late limit.
func (s schedule) following() window {
	return window{shortest: s.regular.shortest, longest: s.lateUntil()}
}

// expectedDay returns the day number the given number of periods from the date (negative for earlier).
func (s schedule) expectedDay(from golem.Date, periods int) int64 {
	return dayOfTime(monthsLater(from, s.months*periods))
}

package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestASeriesIsDueThroughItsOnTimeWindowThenLateThenEnded(t *testing.T) {
	cases := []struct {
		frequency Frequency
		lastSeen  string
		today     string
		standing  Standing
	}{
		{Monthly, "2026-11-28", "2026-12-28", Due},
		{Monthly, "2026-11-28", "2027-01-02", Due},
		{Monthly, "2026-11-28", "2027-01-03", Late},
		{Monthly, "2026-11-28", "2027-02-06", Late},
		{Monthly, "2026-11-28", "2027-02-07", Ended},
		{Quarterly, "2026-09-10", "2026-12-16", Due},
		{Quarterly, "2026-09-10", "2026-12-17", Late},
		{Quarterly, "2026-09-10", "2027-03-23", Late},
		{Quarterly, "2026-09-10", "2027-03-24", Ended},
		{Yearly, "2026-05-22", "2027-06-22", Due},
		{Yearly, "2026-05-22", "2027-06-23", Ended},
	}
	for _, c := range cases {
		assert.Equal(t, c.standing, StandingOf(mustDate(c.lastSeen), c.frequency, mustDate(c.today)), "%s %s %s", c.frequency, c.lastSeen, c.today)
	}
}

func TestACancelledMarkedSeriesEndsSeventyDaysAfterItsLastPaymentAndHasNoUpcomingBills(t *testing.T) {
	paid := monthly("gym", "30.00", "2026-07-15", "2026-08-15", "2026-09-15")
	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))
	day := mustDate("2026-11-25")

	assert.Equal(t, Ended, StandingOf(series.LastSeen, series.Frequency, day))
	assert.Empty(t, dueOn(t, series, day.String()))
}

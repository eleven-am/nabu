package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestASeriesTimingFollowsItsStandingAndNextExpectedDate(t *testing.T) {
	cases := []struct {
		name     string
		lastSeen string
		today    string
		timing   Timing
	}{
		{"before the next payment", "2026-11-28", "2026-12-20", TimingUpcoming},
		{"on the expected day", "2026-11-28", "2026-12-28", TimingUpcoming},
		{"past the expected day inside the regular interval", "2026-11-28", "2027-01-02", TimingAwaiting},
		{"past the regular interval", "2026-11-28", "2027-01-03", TimingOverdue},
		{"past the late window", "2026-11-28", "2027-02-07", TimingEnded},
		{"paid this month with the next one next month", "2026-12-02", "2026-12-10", TimingPaid},
	}
	for _, c := range cases {
		timing, err := TimingOf(mustDate(c.lastSeen), Monthly, mustDate(c.today))
		require.NoError(t, err, c.name)
		assert.Equal(t, c.timing, timing, c.name)
	}
}

func TestAPriceChangeIsRecentForNinetyDays(t *testing.T) {
	today := mustDate("2026-12-08")

	assert.True(t, PriceChangeRecent(mustDate("2026-12-08"), today))
	assert.True(t, PriceChangeRecent(mustDate("2026-09-09"), today))
	assert.False(t, PriceChangeRecent(mustDate("2026-09-08"), today))
}

package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDueWithinCountsTodayAndTheWindowsLastDayButNotTheDayAfter(t *testing.T) {
	today := mustDate("2026-12-30")

	assert.False(t, DueWithin(mustDate("2026-12-29"), today, 3), "yesterday has passed")
	assert.True(t, DueWithin(mustDate("2026-12-30"), today, 3), "today")
	assert.True(t, DueWithin(mustDate("2027-01-01"), today, 3), "the last day of the window, across the year end")
	assert.False(t, DueWithin(mustDate("2027-01-02"), today, 3), "the day after the window")
}

func dueThisMonth(t *testing.T, lastSeen, today string) bool {
	t.Helper()
	due, err := DueThisMonth(mustDate(lastSeen), Monthly, mustDate(today))
	require.NoError(t, err)
	return due
}

func TestDueThisMonthAroundTheMonthEnd(t *testing.T) {
	assert.True(t, dueThisMonth(t, "2026-11-30", "2026-12-31"), "due on the last day of the month")
	assert.False(t, dueThisMonth(t, "2026-12-01", "2026-12-31"), "next due on the first of next month")
	assert.True(t, dueThisMonth(t, "2026-12-01", "2027-01-01"), "the first of the new month is due in the new month")
	assert.True(t, dueThisMonth(t, "2026-10-20", "2027-01-01"), "an overdue payment from an earlier month is still to pay")
}

func TestPaidThisMonthTurnsOverAtMidnightOfTheFirst(t *testing.T) {
	assert.True(t, PaidThisMonth(mustDate("2026-12-31"), mustDate("2026-12-31")))
	assert.False(t, PaidThisMonth(mustDate("2026-12-31"), mustDate("2027-01-01")))
	assert.False(t, PaidThisMonth(mustDate("2025-12-15"), mustDate("2026-12-31")), "the same month of another year")
}

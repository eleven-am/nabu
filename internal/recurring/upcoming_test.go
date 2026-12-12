package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dueOn(t *testing.T, series Series, today string) []string {
	t.Helper()
	bills, err := Upcoming(series, mustDate(today), UpcomingWindowDays)
	require.NoError(t, err)
	listed := make([]string, len(bills))
	for i, bill := range bills {
		listed[i] = bill.On.String() + " " + bill.Amount.String()
	}
	return listed
}

func fixedSeries(frequency Frequency, lastSeen, amount string) Series {
	return Series{Tracked: Tracked{Frequency: frequency}, LastSeen: mustDate(lastSeen), Price: mustDecimal(amount)}
}

func TestUpcomingIncludesAnOccurrenceFallingToday(t *testing.T) {
	assert.Equal(t, []string{"2026-12-10 7"}, dueOn(t, fixedSeries(Monthly, "2026-11-10", "7"), "2026-12-10"))
}

func TestUpcomingIncludesTheLastDayOfTheWindowAndExcludesTheNext(t *testing.T) {
	series := fixedSeries(Monthly, "2026-11-23", "7")

	assert.Equal(t, []string{"2026-12-23 7"}, dueOn(t, series, "2026-12-10"))
	assert.Empty(t, dueOn(t, series, "2026-12-09"))
}

func TestUpcomingCountsAnOverdueUnbookedOccurrenceAsDueToday(t *testing.T) {
	assert.Equal(t, []string{"2026-12-10 7"}, dueOn(t, fixedSeries(Monthly, "2026-11-09", "7"), "2026-12-10"))
}

func TestALateSeriesHasNoUpcomingBills(t *testing.T) {
	assert.Empty(t, dueOn(t, fixedSeries(Monthly, "2026-10-05", "4"), "2026-12-10"))
	assert.Empty(t, dueOn(t, fixedSeries(Quarterly, "2026-06-10", "90"), "2026-12-09"))
}

func TestAnEndedSeriesHasNoUpcomingBills(t *testing.T) {
	assert.Empty(t, dueOn(t, fixedSeries(Monthly, "2026-06-05", "4"), "2026-12-10"))
}

func TestUpcomingKeepsTheDayOfMonthAcrossShortMonths(t *testing.T) {
	series := fixedSeries(Monthly, "2026-01-31", "7")

	bills, err := Upcoming(series, mustDate("2026-02-20"), 40)
	require.NoError(t, err)

	require.Len(t, bills, 2)
	assert.Equal(t, "2026-02-28", bills[0].On.String())
	assert.Equal(t, "2026-03-31", bills[1].On.String())
}

func TestUpcomingRejectsAnUnknownFrequency(t *testing.T) {
	_, err := Upcoming(fixedSeries(Frequency("daily"), "2026-11-12", "7"), mustDate("2026-12-10"), UpcomingWindowDays)

	assert.Error(t, err)
}

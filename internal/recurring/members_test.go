package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheMembersOfAMonthlySeriesAreExactlyItsMonthlyPayments(t *testing.T) {
	paid := append(
		charges("netflix", "EUR", [2]string{"2026-04-11", "39.00"}),
		charges("netflix", "EUR", [2]string{"2026-03-05", "7.00"}, [2]string{"2026-04-05", "7.00"}, [2]string{"2026-05-05", "7.00"}, [2]string{"2026-06-05", "7.00"})...,
	)
	paid = append(paid, charges("spotify", "EUR", [2]string{"2026-05-05", "7.00"})...)
	found := detect(t, paid)
	require.Len(t, found, 1)

	assert.Equal(t, []int{1, 2, 3, 4}, found[0].Members)
	assert.Equal(t, found[0].Members, Follow(paid, found[0].Tracked).Members)
}

func TestTheMembersOfAYearlySeriesAreOnlyItsTwoExactPricePayments(t *testing.T) {
	paid := charges("apple", "EUR",
		[2]string{"2025-09-18", "39.99"},
		[2]string{"2025-11-02", "0.99"},
		[2]string{"2026-02-14", "2.99"},
		[2]string{"2026-09-18", "39.99"},
		[2]string{"2026-10-07", "1.99"},
	)
	found := detectOn(t, reviewDay, paid)
	require.Len(t, found, 1)
	require.Equal(t, Yearly, found[0].Frequency)

	assert.Equal(t, []int{0, 3}, found[0].Members)
}

func TestASeriesThatStoppedBeingPaidStillListsItsPayments(t *testing.T) {
	paid := charges("netflix", "EUR", [2]string{"2026-03-05", "7.00"}, [2]string{"2026-04-05", "7.00"}, [2]string{"2026-05-05", "7.00"})
	found := detectOn(t, mustDate("2026-05-20"), paid)
	require.Len(t, found, 1)
	require.Empty(t, detectOn(t, mustDate("2026-09-01"), paid))

	assert.Equal(t, []int{0, 1, 2}, Follow(paid, found[0].Tracked).Members)
}

func TestClaimedPaymentsAreLeftOutOfDetection(t *testing.T) {
	paid := monthly("netflix", "7.00", "2026-03-05", "2026-04-05", "2026-05-05", "2026-06-05")

	assert.Empty(t, Detect(paid, []bool{false, true, false, false}, today))
}

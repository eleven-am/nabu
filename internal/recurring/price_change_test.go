package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestR5TwoPaymentsInARowAtANewPriceAreAPriceChange(t *testing.T) {
	found := detect(t, charges("spotify", "EUR",
		[2]string{"2026-02-08", "10.99"}, [2]string{"2026-03-08", "10.99"}, [2]string{"2026-04-08", "10.99"},
		[2]string{"2026-05-08", "11.99"}, [2]string{"2026-06-08", "11.99"}))

	require.Len(t, found, 1)
	assert.Equal(t, 5, found[0].Occurrences)
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "10.99", found[0].Change.Value.From.String())
	assert.Equal(t, "11.99", found[0].Change.Value.To.String())
	assert.Equal(t, "2026-05-08", found[0].Change.Value.ChangedOn.String())
}

func TestR5TheNewestPaymentAtANewPriceIsAPriceChange(t *testing.T) {
	found := detect(t, charges("spotify", "EUR",
		[2]string{"2026-03-08", "10.99"}, [2]string{"2026-04-08", "10.99"}, [2]string{"2026-05-08", "10.99"}, [2]string{"2026-06-08", "11.99"}))

	require.Len(t, found, 1)
	assert.Equal(t, 4, found[0].Occurrences)
	assert.Equal(t, "11.99", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "10.99", found[0].Change.Value.From.String())
	assert.Equal(t, "2026-06-08", found[0].Change.Value.ChangedOn.String())
}

func TestR5APriceDecreaseIsAChangeToo(t *testing.T) {
	found := detect(t, charges("gym", "EUR",
		[2]string{"2026-03-10", "30.00"}, [2]string{"2026-04-10", "30.00"}, [2]string{"2026-05-10", "28.00"}, [2]string{"2026-06-10", "28.00"}))

	require.Len(t, found, 1)
	require.True(t, found[0].Change.Valid)
	assert.False(t, found[0].Change.Value.Increased())
	assert.Equal(t, "2026-05-10", found[0].Change.Value.ChangedOn.String())
}

func TestR5ASeriesAtOnePriceHasNoChange(t *testing.T) {
	found := detect(t, monthly("netflix", "7.00", "2026-03-05", "2026-04-05", "2026-05-05", "2026-06-05"))

	require.Len(t, found, 1)
	assert.False(t, found[0].Change.Valid)
}

func TestR5ARiseOfAnySizeConfirmedTwiceContinuesTheChain(t *testing.T) {
	found := detectOn(t, mustDate("2026-08-20"), monthly("netflix", "13.49", "2026-01-05", "2026-02-05", "2026-03-05", "2026-04-05", "2026-05-05", "2026-06-05"),
		monthly("netflix", "15.49", "2026-07-05", "2026-08-05"))

	require.Len(t, found, 1)
	assert.Equal(t, 8, found[0].Occurrences)
	assert.Equal(t, "15.49", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "13.49", found[0].Change.Value.From.String())
	assert.Equal(t, "2026-07-05", found[0].Change.Value.ChangedOn.String())
}

func TestR5ARisePaidOnceThenAnotherNewPriceAreBothChanges(t *testing.T) {
	paid := append(monthly("netflix", "13.49", "2026-01-05", "2026-02-05", "2026-03-05", "2026-04-05", "2026-05-05", "2026-06-05"),
		append(monthly("netflix", "15.49", "2026-07-05"), monthly("netflix", "16.49", "2026-08-05", "2026-09-05")...)...)

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, series.Members)
	assert.Equal(t, "16.49", series.Price.String())
	require.True(t, series.Change.Valid)
	assert.Equal(t, "15.49", series.Change.Value.From.String())
	assert.Equal(t, "2026-08-05", series.Change.Value.ChangedOn.String())
}

func TestAPriceChangeIsAnIncreaseOnlyWhenTheNewPriceIsHigher(t *testing.T) {
	assert.True(t, PriceChange{From: mustDecimal("9.99"), To: mustDecimal("11.99")}.Increased())
	assert.False(t, PriceChange{From: mustDecimal("11.99"), To: mustDecimal("9.99")}.Increased())
	assert.False(t, PriceChange{From: mustDecimal("9.99"), To: mustDecimal("9.99")}.Increased())
}

func edfMonthlyBills() []Charge {
	return charges("edf", "EUR",
		[2]string{"2026-01-05", "113.50"}, [2]string{"2026-02-03", "113.50"}, [2]string{"2026-03-07", "113.50"}, [2]string{"2026-04-04", "113.50"},
		[2]string{"2026-05-05", "148.00"}, [2]string{"2026-06-03", "148.00"}, [2]string{"2026-07-06", "148.00"}, [2]string{"2026-08-04", "148.00"},
		[2]string{"2026-09-03", "148.00"}, [2]string{"2026-10-06", "148.00"}, [2]string{"2026-11-04", "148.00"},
		[2]string{"2026-12-07", "181.41"})
}

func TestRealEDFNewestPriceChargedOnceIsAPriceChange(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-10"), edfMonthlyBills())

	require.Len(t, found, 1)
	assert.Equal(t, 12, found[0].Occurrences)
	assert.Equal(t, "2026-12-07", found[0].LastSeen.String())
	assert.Equal(t, "181.41", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "148", found[0].Change.Value.From.String())
	assert.Equal(t, "181.41", found[0].Change.Value.To.String())
	assert.Equal(t, "2026-12-07", found[0].Change.Value.ChangedOn.String())
	assert.NotEqual(t, Late, StandingOf(found[0].LastSeen, Monthly, mustDate("2026-12-10")))
}

func TestARiseThatReturnsToTheOldPriceIsNotAPriceChange(t *testing.T) {
	found := detect(t, charges("spotify", "EUR",
		[2]string{"2026-01-08", "10.99"}, [2]string{"2026-02-08", "10.99"}, [2]string{"2026-03-08", "10.99"},
		[2]string{"2026-04-08", "12.99"}, [2]string{"2026-05-08", "10.99"}, [2]string{"2026-06-08", "10.99"}))

	require.Len(t, found, 1)
	assert.Equal(t, "10.99", found[0].Price.String())
	assert.Equal(t, "2026-06-08", found[0].LastSeen.String())
	assert.False(t, found[0].Change.Valid)
}

func TestAPurchaseRightAfterANewPriceDoesNotReplaceIt(t *testing.T) {
	paid := charges("amazon", "EUR",
		[2]string{"2026-01-10", "6.99"}, [2]string{"2026-02-10", "6.99"}, [2]string{"2026-03-10", "6.99"},
		[2]string{"2026-04-10", "8.99"}, [2]string{"2026-04-12", "35.00"})

	found := detectOn(t, mustDate("2026-04-13"), paid)

	require.Len(t, found, 1)
	assert.Equal(t, []int{0, 1, 2, 3}, found[0].Members)
	assert.Equal(t, "8.99", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "6.99", found[0].Change.Value.From.String())
	assert.Equal(t, "8.99", found[0].Change.Value.To.String())
	assert.Equal(t, "2026-04-10", found[0].Change.Value.ChangedOn.String())
}

func TestAOneOffChargeWithNothingAfterItIsAcceptedAsAPriceChangeUntilTheOldPriceReturns(t *testing.T) {
	paid := charges("apple", "EUR",
		[2]string{"2026-01-10", "2.99"}, [2]string{"2026-02-10", "2.99"}, [2]string{"2026-03-10", "2.99"},
		[2]string{"2026-04-08", "4.99"})

	found := detectOn(t, mustDate("2026-04-09"), paid)

	require.Len(t, found, 1)
	assert.Equal(t, []int{0, 1, 2, 3}, found[0].Members)
	assert.Equal(t, "4.99", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "2026-04-08", found[0].Change.Value.ChangedOn.String())

	marked := Follow(paid, markedAt(paid, 0, Monthly, Fixed))
	assert.Equal(t, []int{0, 1, 2, 3}, marked.Members)
	assert.Equal(t, "4.99", marked.Price.String())

	paid = append(paid, charges("apple", "EUR", [2]string{"2026-04-10", "2.99"})...)
	returned := Follow(paid, markedAt(paid, 0, Monthly, Fixed))
	assert.Equal(t, []int{0, 1, 2, 4}, returned.Members)
	assert.Equal(t, "2.99", returned.Price.String())
	assert.False(t, returned.Change.Valid)
}

func TestAPurchaseBeforeTheNextChargeAtANewPriceKeepsThatNewPrice(t *testing.T) {
	paid := charges("amazon", "EUR",
		[2]string{"2026-01-10", "6.99"}, [2]string{"2026-02-10", "6.99"}, [2]string{"2026-03-10", "6.99"},
		[2]string{"2026-04-10", "8.99"}, [2]string{"2026-05-07", "35.00"})

	found := detectOn(t, mustDate("2026-05-08"), paid)

	require.Len(t, found, 1)
	assert.Equal(t, []int{0, 1, 2, 3, 4}, found[0].Members)
	assert.Equal(t, "35", found[0].Price.String())
	require.True(t, found[0].Change.Valid)
	assert.Equal(t, "8.99", found[0].Change.Value.From.String())
	assert.Equal(t, "35", found[0].Change.Value.To.String())
	assert.Equal(t, "2026-05-07", found[0].Change.Value.ChangedOn.String())
}

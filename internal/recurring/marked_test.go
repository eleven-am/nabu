package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func markedAt(paid []Charge, at int, frequency Frequency, pricing Pricing) Tracked {
	return Tracked{PayeeKey: paid[at].PayeeKey, Currency: paid[at].Currency, Frequency: frequency, Pricing: pricing, Anchor: Anchor{On: paid[at].BookedOn, Amount: paid[at].Amount}}
}

func memberDates(paid []Charge, series Series) []string {
	dates := make([]string, len(series.Members))
	for i, member := range series.Members {
		dates[i] = paid[member].BookedOn.String() + " " + paid[member].Amount.String()
	}
	return dates
}

func anthropicSubscriptionAmongUsage() []Charge {
	return charges("anthropic", "EUR",
		[2]string{"2026-06-24", "216.00"}, [2]string{"2026-06-30", "54.00"},
		[2]string{"2026-07-24", "216.00"}, [2]string{"2026-07-27", "51.88"},
		[2]string{"2026-08-15", "60.00"}, [2]string{"2026-08-24", "216.00"},
		[2]string{"2026-09-12", "212.24"}, [2]string{"2026-09-24", "216.00"},
		[2]string{"2026-10-05", "52.59"}, [2]string{"2026-10-24", "216.00"},
		[2]string{"2026-11-07", "54.00"}, [2]string{"2026-11-24", "216.00"},
		[2]string{"2026-12-07", "54.00"},
	)
}

func TestAMarkedSubscriptionNeverTakesAMidMonthChargeWithinTenPercent(t *testing.T) {
	paid := append(anthropicSubscriptionAmongUsage(), charges("anthropic", "USD", [2]string{"2026-11-29", "216.00"})...)

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []string{"2026-06-24 216", "2026-07-24 216", "2026-08-24 216", "2026-09-24 216", "2026-10-24 216", "2026-11-24 216"}, memberDates(paid, series))
	assert.Equal(t, "216", series.Price.String())
	assert.Equal(t, "2026-11-24", series.LastSeen.String())
	assert.False(t, series.Change.Valid)
}

func TestAMarkedSubscriptionHasAtMostOnePaymentPerMonth(t *testing.T) {
	paid := append(anthropicSubscriptionAmongUsage(), charges("anthropic", "EUR", [2]string{"2026-09-26", "216.00"})...)

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	months := map[string]int{}
	for _, member := range series.Members {
		months[paid[member].BookedOn.String()[:7]]++
	}
	for month, count := range months {
		assert.Equal(t, 1, count, month)
	}
	assert.Contains(t, memberDates(paid, series), "2026-09-24 216")
}

func TestAHalfPriceMonthWithATopUpIsAMissedPeriodNotAPriceChange(t *testing.T) {
	paid := charges("anthropic", "EUR",
		[2]string{"2026-01-18", "216.00"}, [2]string{"2026-02-18", "216.00"}, [2]string{"2026-03-18", "108.00"}, [2]string{"2026-03-24", "129.47"},
		[2]string{"2026-04-18", "216.00"}, [2]string{"2026-05-18", "216.00"})

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 4, 5}, series.Members)
	assert.Equal(t, "216", series.Price.String())
	assert.False(t, series.Change.Valid)
}

func TestTwoMonthsAtANewPriceAreAPriceChange(t *testing.T) {
	paid := charges("anthropic", "EUR",
		[2]string{"2026-01-18", "216.00"}, [2]string{"2026-02-18", "216.00"}, [2]string{"2026-03-18", "216.00"},
		[2]string{"2026-04-18", "108.00"}, [2]string{"2026-05-18", "108.00"})

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 2, 3, 4}, series.Members)
	assert.Equal(t, "108", series.Price.String())
	require.True(t, series.Change.Valid)
	assert.Equal(t, "216", series.Change.Value.From.String())
	assert.Equal(t, "108", series.Change.Value.To.String())
	assert.Equal(t, "2026-04-18", series.Change.Value.ChangedOn.String())
	assert.Equal(t, series.Members, detect(t, paid)[0].Members)
}

func TestAMarkedSubscriptionAmongOtherChargesTakesANewPriceOncePaidTwiceInARow(t *testing.T) {
	paid := charges("spotify", "EUR",
		[2]string{"2026-02-08", "10.99"}, [2]string{"2026-03-08", "10.99"}, [2]string{"2026-04-08", "10.99"}, [2]string{"2026-04-20", "2.50"},
		[2]string{"2026-05-08", "13.99"}, [2]string{"2026-06-08", "13.99"})

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 2, 4, 5}, series.Members)
	assert.Equal(t, "13.99", series.Price.String())
	require.True(t, series.Change.Valid)
	assert.Equal(t, "10.99", series.Change.Value.From.String())
	assert.Equal(t, "2026-05-08", series.Change.Value.ChangedOn.String())
}

func TestAMarkedSubscriptionFollowsItsNewestPaymentAtANewPrice(t *testing.T) {
	paid := charges("spotify", "EUR",
		[2]string{"2026-03-08", "10.99"}, [2]string{"2026-04-08", "10.99"}, [2]string{"2026-04-20", "2.50"}, [2]string{"2026-05-08", "13.99"})

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 3}, series.Members)
	assert.Equal(t, "13.99", series.Price.String())
	require.True(t, series.Change.Valid)
	assert.Equal(t, "2026-05-08", series.Change.Value.ChangedOn.String())
}

func edfBills() []Charge {
	return charges("edf", "EUR", [2]string{"2026-08-12", "84.10"}, [2]string{"2026-09-14", "61.75"}, [2]string{"2026-10-11", "47.30"}, [2]string{"2026-11-12", "52.90"})
}

func TestAMarkedBillWhoseAmountChangesEveryMonthIsInferredVarying(t *testing.T) {
	paid := edfBills()
	anchor := markedAt(paid, 0, Monthly, Fixed).Anchor

	pricing := InferPricing(paid, "edf", "EUR", Monthly, anchor)
	series := Follow(paid, markedAt(paid, 0, Monthly, pricing))

	assert.Equal(t, Varying, pricing)
	assert.Equal(t, []int{0, 1, 2, 3}, series.Members)
	assert.Equal(t, "52.9", series.Price.String())
	assert.False(t, series.Change.Valid)
}

func TestAVaryingBillTakesOnePaymentPerMonthAndLeavesAnExtraChargeOut(t *testing.T) {
	paid := append(edfBills(), charges("edf", "EUR", [2]string{"2026-08-20", "15.00"})...)

	series := Follow(paid, markedAt(paid, 0, Monthly, Varying))

	assert.Equal(t, []int{0, 1, 2, 3}, series.Members)
	assert.Equal(t, Fixed, InferPricing(paid, "edf", "EUR", Monthly, markedAt(paid, 0, Monthly, Fixed).Anchor))
}

func TestAMarkedSubscriptionIsInferredFixed(t *testing.T) {
	paid := monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")

	assert.Equal(t, Fixed, InferPricing(paid, "netflix", "EUR", Monthly, markedAt(paid, 1, Monthly, Fixed).Anchor))
}

func TestAMarkedYearlySubscriptionAmongOtherChargesFollowsOnlyItsExactPrice(t *testing.T) {
	paid := charges("apple", "EUR",
		[2]string{"2024-09-18", "39.99"}, [2]string{"2024-11-02", "0.99"}, [2]string{"2025-09-18", "39.99"},
		[2]string{"2025-12-01", "37.99"}, [2]string{"2026-09-18", "39.99"})

	series := Follow(paid, markedAt(paid, 2, Yearly, Fixed))

	assert.Equal(t, []int{0, 2, 4}, series.Members)
	assert.Equal(t, 3, series.Occurrences)
}

func TestAnAnchorWithoutAPaymentHasNoMembers(t *testing.T) {
	paid := charges("gym", "EUR", [2]string{"2026-04-10", "30.00"})
	tracked := markedAt(paid, 0, Monthly, Fixed)
	tracked.PayeeKey = "pool"

	series := Follow(paid, tracked)

	assert.Empty(t, series.Members)
	assert.Zero(t, series.Occurrences)
}

func appleTenSkippingMayAmongFiveHundred() []Charge {
	return append(
		monthly("apple", "10.00", "2026-01-05", "2026-02-05", "2026-03-05", "2026-04-05", "2026-06-05", "2026-07-05"),
		monthly("apple", "500.00", "2026-01-03", "2026-02-03", "2026-03-03", "2026-04-03", "2026-05-03", "2026-06-03", "2026-07-03")...)
}

func TestASubscriptionThatSkipsAMonthNeverTakesASiblingAtAnotherPriceAsAPriceChange(t *testing.T) {
	paid := appleTenSkippingMayAmongFiveHundred()
	for _, marked := range []int{0, 5} {
		series := Follow(paid, markedAt(paid, marked, Monthly, Fixed))

		assert.Equal(t, []int{0, 1, 2, 3, 4, 5}, series.Members, "marked at %s", paid[marked].BookedOn)
		assert.Equal(t, "10", series.Price.String())
		assert.False(t, series.Change.Valid)
	}
}

func TestTheSiblingAtTheOtherPriceKeepsOnlyItsOwnPayments(t *testing.T) {
	paid := appleTenSkippingMayAmongFiveHundred()
	for _, marked := range []int{6, 12} {
		series := Follow(paid, markedAt(paid, marked, Monthly, Fixed))

		assert.Equal(t, []int{6, 7, 8, 9, 10, 11, 12}, series.Members, "marked at %s", paid[marked].BookedOn)
		assert.Equal(t, "500", series.Price.String())
		assert.False(t, series.Change.Valid)
	}
}

func TestReconcilingTwoSiblingsAtDifferentPricesRecordsNoPriceChange(t *testing.T) {
	paid := appleTenSkippingMayAmongFiveHundred()
	for _, marked := range []int{0, 5} {
		ten := Known{ID: rowID(1), Tracked: markedAt(paid, marked, Monthly, Fixed), Price: paid[marked].Amount, Marked: true}

		plan := Reconcile(paid, []Known{ten}, mustDate("2026-07-20"))

		require.Len(t, plan.Updates, 1)
		assert.False(t, plan.Updates[0].Series.Change.Valid)
		require.Len(t, plan.Creates, 1)
		assert.Equal(t, "500", plan.Creates[0].Price.String())
		assert.False(t, plan.Creates[0].Change.Valid)
	}
}

func TestALateRetryIsThatMonthsPaymentWhenFollowingAMarkedSeries(t *testing.T) {
	paid := monthly("gym", "7.00", "2026-03-05", "2026-04-15", "2026-05-05", "2026-06-05")

	series := Follow(paid, markedAt(paid, 0, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 2, 3}, series.Members)
}

func TestALatePaymentIsFollowedTheSameFromEitherEndOfAMarkedSeries(t *testing.T) {
	paid := monthly("landlord", "760.00", "2026-03-24", "2026-04-24", "2026-05-25", "2026-06-24", "2026-07-24", "2026-08-31", "2026-10-05", "2026-11-05", "2026-12-07")

	fromFirst := Follow(paid, markedAt(paid, 0, Monthly, Fixed))
	fromLast := Follow(paid, markedAt(paid, len(paid)-1, Monthly, Fixed))

	assert.Equal(t, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, fromFirst.Members)
	assert.Equal(t, fromFirst.Members, fromLast.Members)
}

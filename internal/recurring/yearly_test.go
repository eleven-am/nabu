package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var reviewDay = mustDate("2026-12-09")

func TestYearlyPaymentsAtTheSameExactPriceAreASeries(t *testing.T) {
	for _, payments := range [][]Charge{
		monthly("amazonprime", "69.90", "2025-09-02", "2026-09-02"),
		monthly("apple", "39.99", "2025-09-18", "2026-09-18"),
		monthly("ovh", "19.78", "2025-03-02", "2026-03-02"),
	} {
		found := detectOn(t, reviewDay, payments)

		require.Len(t, found, 1)
		assert.Equal(t, Yearly, found[0].Frequency)
	}
}

func TestTwoSimilarPurchasesAboutAYearApartAreNotAYearlySeries(t *testing.T) {
	cases := map[string][]Charge{
		"two uber rides":    charges("paypal", "EUR", [2]string{"2025-02-16", "14.03"}, [2]string{"2026-02-25", "12.93"}),
		"two more rides":    charges("paypal", "EUR", [2]string{"2025-04-10", "20.93"}, [2]string{"2026-04-05", "20.12"}),
		"two amazon orders": charges("amazon", "EUR", [2]string{"2025-05-05", "18.40"}, [2]string{"2026-07-13", "18.24"}),
		"two coffees":       charges("starbucks", "EUR", [2]string{"2024-12-27", "14.00"}, [2]string{"2026-10-03", "13.95"}),
	}
	for name, payments := range cases {
		assert.Empty(t, detectOn(t, reviewDay, payments), name)
	}
}

func TestAYearlyPaymentThatSkipsAYearIsNotASeries(t *testing.T) {
	assert.Empty(t, detectOn(t, reviewDay, monthly("domain", "15.00", "2024-11-20", "2026-11-20")))
}

func TestAYearlyPriceChangeConfirmedTwiceContinuesTheSeries(t *testing.T) {
	found := detectOn(t, reviewDay, charges("domain", "EUR",
		[2]string{"2023-11-20", "15.00"}, [2]string{"2024-11-20", "15.00"},
		[2]string{"2025-11-20", "18.00"}, [2]string{"2026-11-20", "18.00"}))

	require.Len(t, found, 1)
	assert.Equal(t, Yearly, found[0].Frequency)
	assert.Equal(t, 4, found[0].Occurrences)
	assert.True(t, found[0].Change.Valid)
}

func TestAYearlyChargeIsStillASeriesWithANearPricePurchaseBetween(t *testing.T) {
	found := detectOn(t, reviewDay, charges("apple", "EUR",
		[2]string{"2025-09-18", "39.99"}, [2]string{"2025-11-02", "42.99"}, [2]string{"2026-09-18", "39.99"}))

	require.Len(t, found, 1)
	assert.Equal(t, Yearly, found[0].Frequency)
	assert.Equal(t, 2, found[0].Occurrences)
}

func TestAYearlyPriceChangeConfirmedTwiceIsFoundThroughANearPriceChargeBetween(t *testing.T) {
	found := detectOn(t, reviewDay, charges("domain", "EUR",
		[2]string{"2023-11-20", "15.00"}, [2]string{"2024-11-20", "15.00"},
		[2]string{"2025-11-20", "18.00"}, [2]string{"2026-03-01", "18.50"}, [2]string{"2026-11-20", "18.00"}))

	require.Len(t, found, 1)
	assert.Equal(t, Yearly, found[0].Frequency)
	assert.Equal(t, 4, found[0].Occurrences)
	assert.True(t, found[0].Change.Valid)
}

func TestTheSamePriceTwiceSixMonthsApartIsNotASeries(t *testing.T) {
	assert.Empty(t, detectOn(t, reviewDay, monthly("apple", "69.99", "2026-03-02", "2026-09-01")))
}

func TestTwoPaymentsCloseToAYearApartAreAYearlySeries(t *testing.T) {
	cases := map[string][]Charge{
		"amazon prime": monthly("amazonprime", "69.90", "2025-09-02", "2026-09-02"),
		"ovh":          monthly("ovh", "19.78", "2025-03-02", "2026-03-02"),
		"apple":        monthly("apple", "39.99", "2025-09-22", "2026-09-18"),
	}
	for name, payments := range cases {
		found := detectOn(t, reviewDay, payments)

		require.Len(t, found, 1, name)
		assert.Equal(t, Yearly, found[0].Frequency, name)
	}
}

func TestTwoEqualPaymentsFurtherThanAWeekFromTheAnniversaryAreNotAYearlySeries(t *testing.T) {
	cases := map[string][]Charge{
		"uber eats order": monthly("ubereats", "32.72", "2025-08-20", "2026-09-15"),
		"uber eats fee":   monthly("ubereats", "1.38", "2025-11-07", "2026-11-19"),
		"uber ride":       monthly("uber", "22.00", "2025-04-08", "2026-04-16"),
	}
	for name, payments := range cases {
		assert.Empty(t, detectOn(t, reviewDay, payments), name)
	}
}

func TestThreeYearlyPaymentsKeepTheWholeYearlyWindow(t *testing.T) {
	found := detectOn(t, reviewDay, monthly("insurance", "120.00", "2024-11-20", "2025-11-20", "2026-12-05"))

	require.Len(t, found, 1)
	assert.Equal(t, Yearly, found[0].Frequency)
	assert.Equal(t, 3, found[0].Occurrences)
}

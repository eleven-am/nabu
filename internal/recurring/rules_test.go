package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func monthly(payee, amount string, dates ...string) []Charge {
	entries := make([][2]string, len(dates))
	for i, date := range dates {
		entries[i] = [2]string{date, amount}
	}
	return charges(payee, "EUR", entries...)
}

func TestR1ZeroAmountChargesNeverFormASeries(t *testing.T) {
	assert.Empty(t, detect(t, monthly("cardcheck", "0.00", "2026-04-03", "2026-05-03", "2026-06-03")))
}

func TestR1TheSamePayeeInAnotherCurrencyIsKeptApart(t *testing.T) {
	found := detect(t,
		charges("shop", "EUR", [2]string{"2026-04-05", "5.00"}, [2]string{"2026-05-05", "5.00"}, [2]string{"2026-06-05", "5.00"}),
		charges("shop", "USD", [2]string{"2026-05-05", "5.00"}, [2]string{"2026-06-05", "5.00"}),
	)

	require.Len(t, found, 1)
	assert.Equal(t, "EUR", found[0].Currency)
}

func TestR1PayeesAreGroupedByTheirExactKey(t *testing.T) {
	found := detect(t,
		monthly("uber", "12.00", "2026-04-01", "2026-05-01", "2026-06-01"),
		monthly("ubereats", "12.00", "2026-04-08", "2026-05-08", "2026-06-08"),
	)

	require.Len(t, found, 2)
	assert.Equal(t, 3, found[0].Occurrences)
	assert.Equal(t, 3, found[1].Occurrences)
}

func TestR2ThreeMonthlyPaymentsAreASeries(t *testing.T) {
	found := detect(t, monthly("gym", "30.00", "2026-04-05", "2026-05-05", "2026-06-05"))

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, 3, found[0].Occurrences)
}

func TestR2AMidHistoryGapStaysShown(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-08"), monthly("phone", "23.99", "2026-06-30", "2026-07-31", "2026-08-31", "2026-10-30", "2026-11-30"))

	require.Len(t, found, 1)
	assert.Equal(t, 5, found[0].Occurrences)
	assert.Equal(t, "2026-11-30", found[0].LastSeen.String())
}

func TestR2EveryOtherMonthNeverHasThreePaymentsInConsecutiveMonths(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-08"), monthly("club", "15.00", "2026-01-10", "2026-03-10", "2026-05-10", "2026-07-10", "2026-09-10", "2026-11-10"))

	assert.Empty(t, found)
}

func TestR2OneMissedMonthAfterThreeConsecutivePaymentsKeepsTheChain(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-08"), monthly("club", "15.00", "2026-06-10", "2026-07-10", "2026-08-10", "2026-10-10", "2026-12-07"))

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, 5, found[0].Occurrences)
}

func TestR2TwoMissedMonthsInARowBreakTheChain(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-08"), monthly("club", "15.00", "2026-06-10", "2026-07-10", "2026-08-10", "2026-11-10", "2026-12-07"))

	assert.Empty(t, found)
}

func TestR2APaymentAfterTwoMissedMonthsStartsAFreshChain(t *testing.T) {
	found := detectOn(t, mustDate("2027-01-08"), monthly("club", "15.00", "2026-06-10", "2026-07-10", "2026-08-10", "2026-11-10", "2026-12-10", "2027-01-06"))

	require.Len(t, found, 1)
	assert.Equal(t, 3, found[0].Occurrences)
}

func TestR2ThreeQuarterlyPaymentsAreAQuarterlySeries(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-06"), monthly("insurance", "90.00", "2026-03-10", "2026-06-10", "2026-09-10", "2026-12-01"))

	require.Len(t, found, 1)
	assert.Equal(t, Quarterly, found[0].Frequency)
}

func TestR2TwoPaymentsAYearApartAreAYearlySeries(t *testing.T) {
	found := detectOn(t, mustDate("2026-06-15"), monthly("domain", "15.00", "2025-05-20", "2026-05-22"))

	require.Len(t, found, 1)
	assert.Equal(t, Yearly, found[0].Frequency)
}

func TestR2WeeklyPaymentsAreNotASeries(t *testing.T) {
	assert.Empty(t, detect(t, monthly("market", "25.00", "2026-05-18", "2026-05-25", "2026-06-01", "2026-06-08")))
}

func TestR3ThreePaymentsWithinTenPercentButNotExactAreNotYetASeries(t *testing.T) {
	assert.Empty(t, detect(t, charges("gym", "EUR", [2]string{"2026-04-05", "30.00"}, [2]string{"2026-05-05", "32.90"}, [2]string{"2026-06-05", "30.00"})))
}

func TestR3FourQuietPaymentsWithinTenPercentAreASeries(t *testing.T) {
	found := detect(t, charges("gym", "EUR",
		[2]string{"2026-03-05", "31.20"}, [2]string{"2026-04-05", "30.00"}, [2]string{"2026-05-05", "32.90"}, [2]string{"2026-06-05", "30.00"}))

	require.Len(t, found, 1)
	assert.Equal(t, 4, found[0].Occurrences)
	assert.Equal(t, "30", found[0].Price.String())
}

func TestR3ASingleOffPricePaymentDoesNotLink(t *testing.T) {
	assert.Empty(t, detect(t, charges("gym", "EUR", [2]string{"2026-04-05", "30.00"}, [2]string{"2026-05-05", "40.00"}, [2]string{"2026-06-05", "30.00"})))
}

func TestR3AVaryingBillIsNotASeries(t *testing.T) {
	assert.Empty(t, detect(t, charges("edf", "EUR",
		[2]string{"2026-03-12", "84.10"}, [2]string{"2026-04-14", "61.75"}, [2]string{"2026-05-11", "47.30"}, [2]string{"2026-06-12", "52.90"})))
}

func TestR3UsageChargesInBetweenAreIgnored(t *testing.T) {
	found := detect(t, charges("anthropic", "EUR",
		[2]string{"2026-03-18", "216.00"}, [2]string{"2026-03-25", "52.59"}, [2]string{"2026-04-02", "94.87"},
		[2]string{"2026-04-18", "216.00"}, [2]string{"2026-05-11", "51.88"}, [2]string{"2026-05-18", "216.00"}, [2]string{"2026-06-01", "21.60"}))

	require.Len(t, found, 1)
	assert.Equal(t, "216", found[0].Price.String())
	assert.Equal(t, 3, found[0].Occurrences)
	assert.Equal(t, "2026-05-18", found[0].LastSeen.String())
}

func TestR4AMonthlySeriesIsShownUntilSeventyDaysAfterItsLastPayment(t *testing.T) {
	dates := []string{"2026-09-15", "2026-10-15", "2026-11-15"}
	for _, day := range []string{"2026-12-01", "2026-12-31", "2027-01-24"} {
		assert.Len(t, detectOn(t, mustDate(day), monthly("gym", "30.00", dates...)), 1, day)
	}
	assert.Empty(t, detectOn(t, mustDate("2027-01-25"), monthly("gym", "30.00", dates...)))
}

func TestR4AMonthlySeriesWithoutANovemberPaymentIsLateInDecemberUntilItEnds(t *testing.T) {
	dates := []string{"2026-08-20", "2026-09-20", "2026-10-20"}

	assert.Len(t, detectOn(t, mustDate("2026-12-01"), monthly("gym", "30.00", dates...)), 1)
	assert.Empty(t, detectOn(t, mustDate("2026-12-30"), monthly("gym", "30.00", dates...)))

	found := detectOn(t, mustDate("2026-12-31"), monthly("gym", "30.00", append(dates, "2026-12-20")...))

	require.Len(t, found, 1)
	assert.Equal(t, 4, found[0].Occurrences)
}

func TestR4AQuarterlySeriesIsShownUntilOneMissedQuarterHasPassed(t *testing.T) {
	dates := []string{"2026-03-10", "2026-06-10", "2026-09-10"}

	assert.Len(t, detectOn(t, mustDate("2027-03-23"), monthly("insurance", "90.00", dates...)), 1)
	assert.Empty(t, detectOn(t, mustDate("2027-03-24"), monthly("insurance", "90.00", dates...)))
}

func TestR4AYearlySeriesIsShownForThirteenMonthsAfterItsLastPayment(t *testing.T) {
	dates := []string{"2025-05-20", "2026-05-22"}

	assert.Len(t, detectOn(t, mustDate("2027-06-22"), monthly("domain", "15.00", dates...)), 1)
	assert.Empty(t, detectOn(t, mustDate("2027-06-23"), monthly("domain", "15.00", dates...)))
}

func TestR2PaymentsInARowCannotSkipASimilarPaymentToLookQuarterly(t *testing.T) {
	found := detectOn(t, mustDate("2026-12-08"), monthly("gym", "30.00", "2026-01-10", "2026-02-10", "2026-03-10", "2026-04-10", "2026-05-10", "2026-06-10", "2026-07-10", "2026-08-10", "2026-09-10"))

	assert.Empty(t, found)
}

func TestR2ALatePaymentContinuesTheChain(t *testing.T) {
	found := detectOn(t, mustDate("2026-11-01"), monthly("club", "15.00", "2026-06-10", "2026-07-10", "2026-08-10", "2026-09-24", "2026-10-24"))

	require.Len(t, found, 1)
	assert.Equal(t, 5, found[0].Occurrences)
}

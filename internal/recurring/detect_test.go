package recurring

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var today = mustDate("2026-06-15")

func mustDate(text string) golem.Date {
	date, err := golem.ParseDate(text)
	if err != nil {
		panic(err)
	}
	return date
}

func mustDecimal(text string) golem.Decimal {
	value, err := golem.ParseDecimal(text)
	if err != nil {
		panic(err)
	}
	return value
}

func charges(payee, currency string, entries ...[2]string) []Charge {
	result := make([]Charge, 0, len(entries))
	for _, entry := range entries {
		result = append(result, Charge{PayeeKey: payee, Currency: currency, BookedOn: mustDate(entry[0]), Amount: mustDecimal(entry[1])})
	}
	return result
}

func detectOn(t *testing.T, day golem.Date, groups ...[]Charge) []Series {
	t.Helper()
	var all []Charge
	for _, group := range groups {
		all = append(all, group...)
	}
	return Detect(all, make([]bool, len(all)), day)
}

func detect(t *testing.T, groups ...[]Charge) []Series {
	t.Helper()
	return detectOn(t, today, groups...)
}

func TestNetflixLikeFixedMonthlyChargeIsRecurring(t *testing.T) {
	found := detect(t, charges("netflix", "EUR",
		[2]string{"2026-03-05", "7.00"}, [2]string{"2026-04-05", "7.00"}, [2]string{"2026-05-05", "7.00"}, [2]string{"2026-06-05", "7.00"}))

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "7", found[0].Price.String())
	assert.Equal(t, 4, found[0].Occurrences)
	assert.Equal(t, "2026-06-05", found[0].LastSeen.String())
}

func TestUberLikeVaryingAmountsWithManyChargesPerMonthAreNotRecurring(t *testing.T) {
	found := detect(t, charges("uber", "EUR",
		[2]string{"2026-03-02", "12.30"}, [2]string{"2026-03-09", "18.90"}, [2]string{"2026-04-01", "7.45"}, [2]string{"2026-04-20", "23.10"},
		[2]string{"2026-05-03", "9.80"}, [2]string{"2026-05-04", "15.00"}, [2]string{"2026-06-02", "11.20"}, [2]string{"2026-06-10", "30.05"}))

	assert.Empty(t, found)
}

func TestCoffeeLikeFrequentSameAmountSpendingIsNotRecurring(t *testing.T) {
	found := detect(t, charges("cafe", "EUR",
		[2]string{"2026-05-04", "3.50"}, [2]string{"2026-05-05", "3.50"}, [2]string{"2026-05-08", "3.50"}, [2]string{"2026-05-13", "3.50"},
		[2]string{"2026-05-14", "3.50"}, [2]string{"2026-05-20", "3.50"}, [2]string{"2026-05-27", "3.50"}, [2]string{"2026-06-03", "3.50"}))

	assert.Empty(t, found)
}

func TestAppleLikePayeeWithTwoPricesYieldsTwoSeries(t *testing.T) {
	found := detect(t, charges("apple", "EUR",
		[2]string{"2026-03-03", "0.99"}, [2]string{"2026-03-17", "9.99"},
		[2]string{"2026-04-03", "0.99"}, [2]string{"2026-04-17", "9.99"},
		[2]string{"2026-05-03", "0.99"}, [2]string{"2026-05-17", "9.99"},
		[2]string{"2026-06-03", "0.99"}))

	require.Len(t, found, 2)
	assert.Equal(t, "9.99", found[0].Price.String())
	assert.Equal(t, "0.99", found[1].Price.String())
	assert.Equal(t, 3, found[0].Occurrences)
	assert.Equal(t, 4, found[1].Occurrences)
}

func TestTransfersCountLikeAnyOtherPurchase(t *testing.T) {
	found := detect(t, charges("landlord", "EUR",
		[2]string{"2026-03-01", "850.00"}, [2]string{"2026-04-01", "850.00"}, [2]string{"2026-05-01", "850.00"}, [2]string{"2026-06-01", "850.00"}))

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
}

func TestTwoChargesAreNotEnoughForAMonthlySeries(t *testing.T) {
	assert.Empty(t, detect(t, charges("once", "EUR", [2]string{"2026-05-05", "9.00"}, [2]string{"2026-06-05", "9.00"})))
}

func TestSeriesAreOrderedByAmountDescending(t *testing.T) {
	found := detect(t,
		charges("small", "EUR", [2]string{"2026-04-05", "5.00"}, [2]string{"2026-05-05", "5.00"}, [2]string{"2026-06-05", "5.00"}),
		charges("big", "EUR", [2]string{"2026-04-06", "50.00"}, [2]string{"2026-05-06", "50.00"}, [2]string{"2026-06-06", "50.00"}),
	)

	require.Len(t, found, 2)
	assert.Equal(t, "big", found[0].PayeeKey)
	assert.Equal(t, "small", found[1].PayeeKey)
}

func TestThreeExactMonthlyPaymentsAreASeries(t *testing.T) {
	found := detectOn(t, reviewDay, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05"))

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "13.49", found[0].Price.String())
	assert.Equal(t, Fixed, found[0].Pricing)
	assert.Equal(t, "2026-11-05", found[0].Anchor.On.String())
}

func TestThreeMonthlyPaymentsOfAboutTheSameAmountAreNotASeries(t *testing.T) {
	assert.Empty(t, detectOn(t, reviewDay, charges("volta", "EUR",
		[2]string{"2026-09-14", "5.99"}, [2]string{"2026-10-13", "6.20"}, [2]string{"2026-11-14", "5.80"})))
}

func TestEverydayShoppingIsNotRecurring(t *testing.T) {
	cases := map[string][]Charge{
		"starbucks": charges("starbucks", "EUR",
			[2]string{"2026-08-04", "4.60"}, [2]string{"2026-08-19", "4.60"}, [2]string{"2026-09-03", "5.10"}, [2]string{"2026-09-17", "4.60"},
			[2]string{"2026-10-02", "4.60"}, [2]string{"2026-10-30", "4.90"}, [2]string{"2026-11-04", "4.60"}, [2]string{"2026-12-01", "4.60"}),
		"uber eats": charges("ubereats", "EUR",
			[2]string{"2026-08-02", "21.45"}, [2]string{"2026-08-29", "23.10"}, [2]string{"2026-09-14", "16.80"}, [2]string{"2026-09-28", "22.40"},
			[2]string{"2026-10-17", "45.60"}, [2]string{"2026-10-27", "21.90"}, [2]string{"2026-11-21", "17.25"}, [2]string{"2026-11-26", "22.75"}),
		"amazon marketplace": charges("amazonmarketplace", "EUR",
			[2]string{"2026-07-11", "18.99"}, [2]string{"2026-08-09", "18.99"}, [2]string{"2026-08-23", "42.50"}, [2]string{"2026-09-08", "18.99"},
			[2]string{"2026-09-19", "18.99"}, [2]string{"2026-10-07", "7.49"}, [2]string{"2026-11-06", "18.99"}),
	}
	for name, paid := range cases {
		assert.Empty(t, detectOn(t, reviewDay, paid), name)
	}
}

func TestAForeignCurrencySubscriptionWithFourQuietMonthsWithinTenPercentIsASeries(t *testing.T) {
	found := detectOn(t, reviewDay, charges("github", "USD",
		[2]string{"2026-08-03", "10.20"}, [2]string{"2026-09-03", "10.45"}, [2]string{"2026-10-03", "9.95"}, [2]string{"2026-11-03", "10.30"}))

	require.Len(t, found, 1)
	assert.Equal(t, "USD", found[0].Currency)
	assert.Equal(t, 4, found[0].Occurrences)
}

func TestAForeignCurrencySubscriptionNeedsFourQuietMonths(t *testing.T) {
	cases := map[string][]Charge{
		"three months": charges("github", "USD",
			[2]string{"2026-09-03", "10.45"}, [2]string{"2026-10-03", "9.95"}, [2]string{"2026-11-03", "10.30"}),
		"busy payee": charges("github", "USD",
			[2]string{"2026-08-03", "10.20"}, [2]string{"2026-09-03", "10.45"}, [2]string{"2026-09-21", "4.00"}, [2]string{"2026-10-03", "9.95"}, [2]string{"2026-11-03", "10.30"}),
	}
	for name, paid := range cases {
		assert.Empty(t, detectOn(t, reviewDay, paid), name)
	}
}

func TestAPaymentOfAboutItsPriceBeforeThreeCleanMonthsLeavesThoseMonthsAsTheSeries(t *testing.T) {
	paid := charges("anthropic", "EUR",
		[2]string{"2026-08-24", "216.00"}, [2]string{"2026-09-12", "212.24"}, [2]string{"2026-09-24", "216.00"}, [2]string{"2026-10-24", "216.00"}, [2]string{"2026-11-24", "216.00"})

	found := detectOn(t, reviewDay, paid)

	require.Len(t, found, 1)
	assert.Equal(t, "2026-09-24", found[0].Anchor.On.String())
	assert.Equal(t, []string{"2026-09-24 216", "2026-10-24 216", "2026-11-24 216"}, memberDates(paid, found[0]))
}

func TestAnExactSeriesIsNotFoundWhenAPaymentOfAboutItsPriceSitsInsideItsLastThreeMonths(t *testing.T) {
	found := detectOn(t, reviewDay, charges("anthropic", "EUR",
		[2]string{"2026-08-24", "216.00"}, [2]string{"2026-09-24", "216.00"}, [2]string{"2026-10-12", "212.24"}, [2]string{"2026-10-24", "216.00"}, [2]string{"2026-11-24", "216.00"}))

	assert.Empty(t, found)
}

func TestALateRetryIsThatMonthsPaymentAndTheChainCarriesOn(t *testing.T) {
	paid := monthly("gym", "7.00", "2026-03-05", "2026-04-15", "2026-05-05", "2026-06-05", "2026-07-05", "2026-08-05")

	found := detectOn(t, mustDate("2026-08-20"), paid)

	require.Len(t, found, 1)
	assert.Equal(t, []int{0, 1, 2, 3, 4, 5}, found[0].Members)
	assert.Equal(t, 6, found[0].Occurrences)
}

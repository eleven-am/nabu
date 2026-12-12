package recurring

import (
	"bufio"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/ledger"
)

var december = mustDate("2027-12-08")

func keyOfLine(text string) string {
	return ledger.PayeeKeyOf(ledger.Record{Direction: ledger.Debit, Remittance: text})
}

func linesTo(text, amount string, dates ...string) []Charge {
	return monthly(keyOfLine(text), amount, dates...)
}

func TestSampleRentToMarchandIsFound(t *testing.T) {
	found := detectOn(t, december, linesTo("VIR SEPA MARCHAND ELOISE", "760.00",
		"2027-01-02", "2027-02-02", "2027-03-02", "2027-03-31", "2027-05-04", "2027-06-01", "2027-07-01", "2027-07-31", "2027-08-31", "2027-10-01", "2027-11-02"))

	require.Len(t, found, 1)
	assert.Equal(t, "marchandeloise", found[0].PayeeKey)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, 11, found[0].Occurrences)
}

func TestSampleBouyguesWithTheRepeatedSeptemberEndingIsOneUnbrokenChain(t *testing.T) {
	history := linesTo("PRLV SEPA BOUYGUES TELECOM", "19.99",
		"2026-12-30", "2027-01-30", "2027-02-27", "2027-03-31", "2027-04-30", "2027-05-29", "2027-06-30", "2027-07-31", "2027-08-31", "2027-10-30", "2027-11-30")
	september := linesTo("PRLV SEPA BOUYGUES TELECOM BOUYGUES TELE", "19.99", "2027-09-30")

	found := detectOn(t, december, history, september)

	require.Equal(t, "bouyguestelecom", september[0].PayeeKey)
	require.Len(t, found, 1)
	assert.Equal(t, "bouyguestelecom", found[0].PayeeKey)
	assert.Equal(t, 12, found[0].Occurrences)
	assert.Equal(t, "2027-11-30", found[0].LastSeen.String())
}

func TestSampleUberEatsOrdersAreNotRecurring(t *testing.T) {
	orders := charges(keyOfLine("Uber * Eats"), "EUR",
		[2]string{"2027-06-03", "24.17"}, [2]string{"2027-06-11", "28.90"}, [2]string{"2027-06-19", "21.05"}, [2]string{"2027-06-27", "39.80"},
		[2]string{"2027-07-04", "26.35"}, [2]string{"2027-07-12", "22.40"}, [2]string{"2027-07-25", "33.65"},
		[2]string{"2027-08-02", "19.30"}, [2]string{"2027-08-19", "24.17"}, [2]string{"2027-08-28", "41.15"},
		[2]string{"2027-09-03", "27.45"}, [2]string{"2027-09-14", "18.20"}, [2]string{"2027-09-26", "31.90"},
		[2]string{"2027-10-05", "26.70"}, [2]string{"2027-10-17", "43.10"}, [2]string{"2027-10-29", "22.85"},
		[2]string{"2027-11-08", "29.60"}, [2]string{"2027-11-21", "19.75"}, [2]string{"2027-12-02", "34.40"})

	assert.Empty(t, detectOn(t, december, orders))
}

func anthropicHistory(t *testing.T) []Charge {
	t.Helper()
	file, err := os.Open("testdata/anthropic_history.txt")
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	var history []Charge
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		history = append(history, Charge{PayeeKey: "anthropic", Currency: "EUR", BookedOn: mustDate(fields[0]), Amount: mustDecimal(fields[1])})
	}
	require.NoError(t, scanner.Err())
	return history
}

func positionOf(t *testing.T, charges []Charge, on, amount string) int {
	t.Helper()
	for at, charge := range charges {
		if charge.BookedOn.String() == on && compareAmounts(charge.Amount, mustDecimal(amount)) == 0 {
			return at
		}
	}
	require.FailNow(t, "no charge", "%s %s", on, amount)
	return -1
}

func anthropicMarkedAt(t *testing.T, history []Charge, on string) Tracked {
	t.Helper()
	paid := history[positionOf(t, history, on, "150.00")]
	return Tracked{PayeeKey: "anthropic", Currency: "EUR", Frequency: Monthly, Pricing: Fixed, Anchor: Anchor{On: paid.BookedOn, Amount: paid.Amount}}
}

func TestSampleAnthropicHistoryIsOneMonthlySubscriptionWithoutItsUsageCharges(t *testing.T) {
	history := anthropicHistory(t)

	found := detectOn(t, december, history)

	require.Len(t, found, 1)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "150", found[0].Price.String())
	assert.Equal(t, 10, found[0].Occurrences)
	assert.Equal(t, "2027-11-28", found[0].LastSeen.String())
	next, err := NextExpected(found[0].LastSeen, found[0].Frequency)
	require.NoError(t, err)
	assert.Equal(t, "2027-12-28", next.String())
	for _, member := range found[0].Members {
		assert.Equal(t, "150", history[member].Amount.String(), history[member].BookedOn.String())
	}
	assert.False(t, found[0].Change.Valid)
}

func TestSampleAnthropicMarkedFromAFullPriceChargeIsTheDetectedSeries(t *testing.T) {
	history := anthropicHistory(t)
	tracked := anthropicMarkedAt(t, history, "2027-06-24")

	marked := Follow(history, tracked)

	assert.Equal(t, detectOn(t, december, history)[0].Members, marked.Members)
	assert.Equal(t, "150", marked.Price.String())
	assert.Equal(t, "2027-11-28", marked.LastSeen.String())
	assert.False(t, marked.Contains(positionOf(t, history, "2027-12-07", "38.60")))
	assert.Equal(t, Fixed, InferPricing(history, "anthropic", "EUR", Monthly, tracked.Anchor))
}

func TestSampleAnthropicNewUsageChargesLeaveTheMarkedSeriesUnchanged(t *testing.T) {
	history := anthropicHistory(t)
	tracked := anthropicMarkedAt(t, history, "2027-06-24")
	before := Follow(history, tracked)

	after := Follow(append(history, charges("anthropic", "EUR", [2]string{"2027-12-12", "38.60"}, [2]string{"2027-12-20", "43.90"})...), tracked)

	assert.Equal(t, before, after)
}

func chatGPTHistory(extra ...string) []Charge {
	dates := append([]string{
		"2027-05-12", "2027-05-15", "2027-05-18", "2027-06-09", "2027-06-12", "2027-06-12",
		"2027-07-09", "2027-07-12", "2027-07-13", "2027-08-09", "2027-08-12",
		"2027-09-30", "2027-10-31", "2027-11-30",
	}, extra...)
	return append(monthly("chatgpt", "199.00", dates...), monthly("openaichatgptsubscr", "199.00", "2027-08-31")...)
}

func TestSampleChatGPTIsTheCleanMonthlyRunAfterItsMessySummer(t *testing.T) {
	history := chatGPTHistory()

	found := detectOn(t, december, history)

	require.Len(t, found, 1)
	assert.Equal(t, "chatgpt", found[0].PayeeKey)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "199", found[0].Price.String())
	assert.Equal(t, "2027-09-30", found[0].Anchor.On.String())
	assert.Equal(t, []string{"2027-09-30 199", "2027-10-31 199", "2027-11-30 199"}, memberDates(history, found[0]))
}

func TestSampleChatGPTPaymentsHeldByItsDetectedSeriesAreItsCleanRun(t *testing.T) {
	history := chatGPTHistory()
	created := Reconcile(history, nil, december).Creates
	require.Len(t, created, 1)
	row := Known{ID: rowID(1), Tracked: created[0].Tracked, Price: created[0].Price}

	held := Holdings(history, []Known{row})[row.ID]

	assert.Equal(t, created[0].Members, held)
}

func TestSampleChatGPTWithAnExtraPaymentInsideItsRecentRunIsNotRecurring(t *testing.T) {
	assert.Empty(t, detectOn(t, december, chatGPTHistory("2027-11-14")))
}

func TestSampleRentWithTwoPaymentsInMarchIsTheCleanMonthlyRunSinceThen(t *testing.T) {
	history := linesTo("VIR SEPA MARCHAND ELOISE", "760.00",
		"2027-01-02", "2027-02-06", "2027-03-07", "2027-03-24", "2027-04-24", "2027-05-25", "2027-06-24", "2027-07-24", "2027-08-31", "2027-10-05", "2027-11-05", "2027-12-07")

	found := detectOn(t, december, history)

	require.Len(t, found, 1)
	assert.Equal(t, "marchandeloise", found[0].PayeeKey)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "760", found[0].Price.String())
	assert.Equal(t, "2027-03-24", found[0].Anchor.On.String())
	assert.Equal(t, "2027-12-07", found[0].LastSeen.String())
	assert.Equal(t, 9, found[0].Occurrences)
}

func anthropicSinceTheWebsiteMerge() []Charge {
	history := charges("anthropic", "EUR",
		[2]string{"2025-12-20", "15.40"}, [2]string{"2026-01-20", "15.40"}, [2]string{"2026-02-20", "15.40"}, [2]string{"2026-02-27", "128.80"},
		[2]string{"2026-04-04", "5.35"}, [2]string{"2026-06-16", "49.60"}, [2]string{"2026-07-16", "150.00"}, [2]string{"2026-08-16", "150.00"},
		[2]string{"2026-09-16", "150.00"}, [2]string{"2026-10-16", "15.40"}, [2]string{"2026-10-19", "62.35"}, [2]string{"2026-11-18", "148.05"},
		[2]string{"2026-12-15", "43.90"}, [2]string{"2026-12-18", "150.00"}, [2]string{"2027-01-08", "43.90"}, [2]string{"2027-01-13", "15.40"},
		[2]string{"2027-01-18", "150.00"}, [2]string{"2027-01-25", "35.20"}, [2]string{"2027-01-25", "68.45"}, [2]string{"2027-02-02", "37.85"},
		[2]string{"2027-02-11", "34.70"}, [2]string{"2027-02-18", "150.00"}, [2]string{"2027-03-18", "75.00"}, [2]string{"2027-03-24", "87.40"},
		[2]string{"2027-04-15", "17.95"}, [2]string{"2027-04-24", "150.00"}, [2]string{"2027-05-24", "0.00"}, [2]string{"2027-06-24", "150.00"},
		[2]string{"2027-07-24", "150.00"}, [2]string{"2027-08-24", "150.00"}, [2]string{"2027-08-24", "0.00"}, [2]string{"2027-09-24", "75.00"},
		[2]string{"2027-09-28", "84.15"}, [2]string{"2027-10-28", "150.00"}, [2]string{"2027-11-28", "150.00"}, [2]string{"2027-12-06", "38.60"})
	history = append(history, charges("anthropic", "USD", [2]string{"2027-08-24", "0.00"})...)
	return append(history, charges("claudeaisubscription", "EUR", [2]string{"2027-05-24", "150.00"})...)
}

func TestSampleAnthropicSinceTheWebsiteMergeIsAMonthlySubscription(t *testing.T) {
	history := anthropicSinceTheWebsiteMerge()

	found := detectOn(t, december, history)

	require.Len(t, found, 1)
	assert.Equal(t, "anthropic", found[0].PayeeKey)
	assert.Equal(t, Monthly, found[0].Frequency)
	assert.Equal(t, "150", found[0].Price.String())
	assert.Equal(t, "2027-11-28", found[0].LastSeen.String())
	assert.Subset(t, memberDates(history, found[0]), []string{"2027-06-24 150", "2027-07-24 150", "2027-08-24 150", "2027-10-28 150", "2027-11-28 150"})
}

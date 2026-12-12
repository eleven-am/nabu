package store

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func spendingLine(t *testing.T, categorised bool, total string) CategoryTotal {
	t.Helper()
	amount, err := golem.ParseDecimal(total)
	require.NoError(t, err)
	line := CategoryTotal{Currency: "EUR", Total: amount}
	if categorised {
		line.Category = &golem.Row[Category]{}
	}
	return line
}

func coverageOf(t *testing.T, lines ...CategoryTotal) *int32 {
	t.Helper()
	spending, err := categorySpendingOf(lines)
	require.NoError(t, err)
	return spending.Coverage
}

func percent(value int32) *int32 {
	return &value
}

func TestCoverageIsTheCategorisedShareOfSpendingRoundedDown(t *testing.T) {
	assert.Equal(t, percent(2), coverageOf(t, spendingLine(t, true, "11.65"), spendingLine(t, false, "400")))
	assert.Equal(t, percent(100), coverageOf(t, spendingLine(t, true, "8.4")))
	assert.Equal(t, percent(61), coverageOf(t, spendingLine(t, true, "100"), spendingLine(t, true, "-20"), spendingLine(t, false, "50")))
	assert.Equal(t, percent(100), coverageOf(t, spendingLine(t, true, "100"), spendingLine(t, false, "-30")))
}

func TestCoverageIsZeroWhenThereIsSpendingButNothingIsCategorised(t *testing.T) {
	assert.Equal(t, percent(0), coverageOf(t, spendingLine(t, false, "400")))
	assert.Equal(t, percent(0), coverageOf(t, spendingLine(t, true, "-20"), spendingLine(t, false, "100")))
}

func TestCoverageIsUnknownWithoutPositiveSpending(t *testing.T) {
	assert.Nil(t, coverageOf(t))
	assert.Nil(t, coverageOf(t, spendingLine(t, true, "-210.15"), spendingLine(t, false, "50")))
	assert.Nil(t, coverageOf(t, spendingLine(t, true, "40"), spendingLine(t, true, "-90")))
}

func TestCategorySpendingListsTheLargestFirst(t *testing.T) {
	spending, err := categorySpendingOf([]CategoryTotal{spendingLine(t, true, "11.65"), spendingLine(t, false, "400"), spendingLine(t, true, "-3")})
	require.NoError(t, err)

	totals := make([]string, len(spending.Categories))
	for i, line := range spending.Categories {
		totals[i] = line.Total.String()
	}
	assert.Equal(t, []string{"400", "11.65", "-3"}, totals)
}

package recurring

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextExpectedAdvancesByCalendarUnits(t *testing.T) {
	cases := []struct {
		name      string
		lastSeen  string
		frequency Frequency
		expected  string
	}{
		{"monthly keeps the day", "2026-06-05", Monthly, "2026-07-05"},
		{"monthly clamps 31 January to 28 February", "2026-01-31", Monthly, "2026-02-28"},
		{"monthly clamps 31 January to 29 February in a leap year", "2028-01-31", Monthly, "2028-02-29"},
		{"monthly crosses a year end", "2026-12-15", Monthly, "2027-01-15"},
		{"quarterly adds three months", "2026-11-30", Quarterly, "2027-02-28"},
		{"yearly keeps the day", "2026-03-10", Yearly, "2027-03-10"},
		{"yearly clamps 29 February", "2028-02-29", Yearly, "2029-02-28"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next, err := NextExpected(mustDate(c.lastSeen), c.frequency)
			require.NoError(t, err)
			assert.Equal(t, c.expected, next.String())
		})
	}
}

func TestNextExpectedRejectsAnUnknownFrequency(t *testing.T) {
	_, err := NextExpected(mustDate("2026-06-05"), Frequency("daily"))

	assert.Error(t, err)
}

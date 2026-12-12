package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestASummaryPastItsBoundCountsWhatItLeftOut(t *testing.T) {
	shown, omitted := withinBound([]string{"EUR", "GBP", "USD", "CHF"}, 2)

	assert.Equal(t, []string{"EUR", "GBP"}, shown)
	assert.Equal(t, int32(2), omitted)
}

func TestASummaryWithinItsBoundLeavesNothingOut(t *testing.T) {
	shown, omitted := withinBound([]string{"EUR", "GBP"}, 2)

	assert.Equal(t, []string{"EUR", "GBP"}, shown)
	assert.Zero(t, omitted)
}

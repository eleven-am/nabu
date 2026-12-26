package store

const (
	maxSummaryCurrencies = 20
	maxBillShortfalls    = 20
)

// withinBound returns the first bound lines and the number of lines dropped, which is zero when lines
// already fit.
func withinBound[T any](lines []T, bound int) ([]T, int32) {
	if len(lines) <= bound {
		return lines, 0
	}
	return lines[:bound], int32(len(lines) - bound)
}

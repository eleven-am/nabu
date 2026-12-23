package recurring

import (
	"math/big"

	"github.com/eleven-am/golem/go/golem"
)

// bandTolerance is the largest relative difference, 10 percent, at which two amounts still count as the same price.
var bandTolerance = big.NewRat(10, 100)

// ratOf converts a decimal to an exact rational so comparisons never lose precision.
func ratOf(value golem.Decimal) *big.Rat {
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(value.Scale())), nil)
	return new(big.Rat).SetFrac(big.NewInt(value.Coefficient()), denominator)
}

// SameAmountBand reports whether two amounts are within 10 percent of each other,
// measured against the larger of the two magnitudes. Two zero amounts are in the
// same band; zero against a non-zero amount is not.
func SameAmountBand(a, b golem.Decimal) bool {
	return relativeDifference(a, b).Cmp(bandTolerance) <= 0
}

// relativeDifference returns |a-b| divided by the larger of |a| and |b|. When both
// amounts are zero it returns zero.
func relativeDifference(a, b golem.Decimal) *big.Rat {
	left, right := ratOf(a), ratOf(b)
	larger := new(big.Rat).Abs(left)
	if other := new(big.Rat).Abs(right); other.Cmp(larger) > 0 {
		larger = other
	}
	difference := new(big.Rat).Sub(left, right)
	difference.Abs(difference)
	if larger.Sign() == 0 {
		return difference
	}
	return difference.Quo(difference, larger)
}

// isZero reports whether the amount is exactly zero.
func isZero(amount golem.Decimal) bool {
	return ratOf(amount).Sign() == 0
}

// compareAmounts returns -1, 0 or 1 as a is less than, equal to or greater than b.
func compareAmounts(a, b golem.Decimal) int {
	return ratOf(a).Cmp(ratOf(b))
}

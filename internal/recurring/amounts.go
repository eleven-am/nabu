package recurring

import (
	"math/big"

	"github.com/eleven-am/golem/go/golem"
)

var bandTolerance = big.NewRat(10, 100)

func ratOf(value golem.Decimal) *big.Rat {
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(value.Scale())), nil)
	return new(big.Rat).SetFrac(big.NewInt(value.Coefficient()), denominator)
}

func SameAmountBand(a, b golem.Decimal) bool {
	return relativeDifference(a, b).Cmp(bandTolerance) <= 0
}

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

func isZero(amount golem.Decimal) bool {
	return ratOf(amount).Sign() == 0
}

func compareAmounts(a, b golem.Decimal) int {
	return ratOf(a).Cmp(ratOf(b))
}

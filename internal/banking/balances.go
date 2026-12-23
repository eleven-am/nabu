package banking

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/eleven-am/golem/go/golem"
)

var balanceTypesByPreference = []string{"ITBD", "CLBD", "OPBD", "ITAV", "CLAV", "OPAV", "PRCD", "FWAV", "XPCD", "INFO", "OTHR"}

const fillerBalanceType = "OTHR"

// BalanceCandidate identifies one stored balance reading by its ID, its ISO 20022 balance
// type code (for example CLBD) and the day it applies to.
type BalanceCandidate struct {
	ID   golem.UUID
	Type string
	AsOf golem.Date
}

// BalanceRange is the lowest and highest amount seen for one balance type.
type BalanceRange struct {
	Type    string
	Lowest  golem.Decimal
	Highest golem.Decimal
}

// BalanceTypesByPreference returns the supported balance type codes, most preferred
// first. The caller owns the returned slice.
func BalanceTypesByPreference() []string {
	return append([]string(nil), balanceTypesByPreference...)
}

// OnlyFillerBalances reports whether the ranges are non-empty and every one is the
// placeholder type OTHR with both its lowest and highest amount equal to zero, which
// banks send when they hold no real balance.
func OnlyFillerBalances(ranges []BalanceRange) bool {
	if len(ranges) == 0 {
		return false
	}
	for _, balanceRange := range ranges {
		if !isFillerBalance(balanceRange.Type, balanceRange.Lowest) || !isFillerBalance(balanceRange.Type, balanceRange.Highest) {
			return false
		}
	}
	return true
}

// isFillerBalance reports whether a balance is a zero amount of the placeholder type.
func isFillerBalance(balanceType string, amount golem.Decimal) bool {
	return balanceType == fillerBalanceType && amount.Coefficient() == 0
}

// PreferredBalance picks the balance to show from candidates: the one with the latest day,
// and among those the most preferred type. Candidates of unsupported types are
// ignored; the boolean is false when no candidate qualifies.
func PreferredBalance(candidates []BalanceCandidate) (BalanceCandidate, bool) {
	var preferred BalanceCandidate
	found := false
	for _, candidate := range candidates {
		if _, supported := balanceRankOf(candidate.Type); !supported {
			continue
		}
		if !found || prefers(candidate, preferred) {
			preferred, found = candidate, true
		}
	}
	return preferred, found
}

// PreferredBalancePerDay keeps one candidate per day, the one with the most preferred
// type, and returns them sorted by day, oldest first. Candidates of unsupported types
// are ignored.
func PreferredBalancePerDay(candidates []BalanceCandidate) []BalanceCandidate {
	byDay := make(map[golem.Date]BalanceCandidate)
	for _, candidate := range candidates {
		if _, supported := balanceRankOf(candidate.Type); !supported {
			continue
		}
		if current, present := byDay[candidate.AsOf]; !present || prefers(candidate, current) {
			byDay[candidate.AsOf] = candidate
		}
	}
	days := make([]BalanceCandidate, 0, len(byDay))
	for _, candidate := range byDay {
		days = append(days, candidate)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].AsOf.String() < days[j].AsOf.String() })
	return days
}

// prefers reports whether candidate should replace current: a later day wins, and on the
// same day the more preferred type wins. Both types must be supported.
func prefers(candidate, current BalanceCandidate) bool {
	if candidate.AsOf != current.AsOf {
		return candidate.AsOf.String() > current.AsOf.String()
	}
	candidateRank, _ := balanceRankOf(candidate.Type)
	currentRank, _ := balanceRankOf(current.Type)
	return candidateRank < currentRank
}

// balanceRankOf returns the position of a type in the preference order, 0 being the most
// preferred, and false when the type is not supported.
func balanceRankOf(balanceType string) (int, bool) {
	for rank, candidateType := range balanceTypesByPreference {
		if balanceType == candidateType {
			return rank, true
		}
	}
	return 0, false
}

// SumAmounts adds amounts exactly, without rounding, and returns the total at the largest
// scale among the inputs. An empty list sums to zero. It returns an error when an
// amount is not a valid decimal or the total is out of range.
func SumAmounts(amounts []golem.Decimal) (golem.Decimal, error) {
	total := new(big.Rat)
	scale := 0
	for _, amount := range amounts {
		value, ok := new(big.Rat).SetString(amount.String())
		if !ok {
			return golem.Decimal{}, fmt.Errorf("amount %q is not a decimal", amount)
		}
		total.Add(total, value)
		scale = max(scale, int(amount.Scale()))
	}
	sum, err := golem.ParseDecimal(total.FloatString(scale))
	if err != nil {
		return golem.Decimal{}, fmt.Errorf("sum of %d amounts is out of range: %w", len(amounts), err)
	}
	return sum, nil
}

// CompareAmounts compares two amounts exactly and returns -1, 0 or 1 when a is less than,
// equal to or greater than b. It returns an error when either is not a valid decimal.
func CompareAmounts(a, b golem.Decimal) (int, error) {
	left, ok := new(big.Rat).SetString(a.String())
	if !ok {
		return 0, fmt.Errorf("amount %q is not a decimal", a)
	}
	right, ok := new(big.Rat).SetString(b.String())
	if !ok {
		return 0, fmt.Errorf("amount %q is not a decimal", b)
	}
	return left.Cmp(right), nil
}

// AmountRat returns the exact rational value of amount, from its coefficient and scale.
func AmountRat(amount golem.Decimal) *big.Rat {
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(amount.Scale())), nil)
	return new(big.Rat).SetFrac(big.NewInt(amount.Coefficient()), denominator)
}

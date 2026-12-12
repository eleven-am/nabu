package banking

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/eleven-am/golem/go/golem"
)

var balanceTypesByPreference = []string{"ITBD", "CLBD", "OPBD", "ITAV", "CLAV", "OPAV", "PRCD", "FWAV", "XPCD", "INFO", "OTHR"}

const fillerBalanceType = "OTHR"

type BalanceCandidate struct {
	ID   golem.UUID
	Type string
	AsOf golem.Date
}

type BalanceRange struct {
	Type    string
	Lowest  golem.Decimal
	Highest golem.Decimal
}

func BalanceTypesByPreference() []string {
	return append([]string(nil), balanceTypesByPreference...)
}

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

func isFillerBalance(balanceType string, amount golem.Decimal) bool {
	return balanceType == fillerBalanceType && amount.Coefficient() == 0
}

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

func prefers(candidate, current BalanceCandidate) bool {
	if candidate.AsOf != current.AsOf {
		return candidate.AsOf.String() > current.AsOf.String()
	}
	candidateRank, _ := balanceRankOf(candidate.Type)
	currentRank, _ := balanceRankOf(current.Type)
	return candidateRank < currentRank
}

func balanceRankOf(balanceType string) (int, bool) {
	for rank, candidateType := range balanceTypesByPreference {
		if balanceType == candidateType {
			return rank, true
		}
	}
	return 0, false
}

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

func AmountRat(amount golem.Decimal) *big.Rat {
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(amount.Scale())), nil)
	return new(big.Rat).SetFrac(big.NewInt(amount.Coefficient()), denominator)
}

package recurring

import (
	"maps"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

// totalsOf sums the entries' amounts per currency, ordered by currency code.
func totalsOf(entries []followed) ([]CurrencyTotal, error) {
	amounts := make(map[string][]golem.Decimal)
	for _, entry := range entries {
		amounts[entry.Currency] = append(amounts[entry.Currency], entry.Amount)
	}
	currencies := slices.Sorted(maps.Keys(amounts))
	totals := make([]CurrencyTotal, len(currencies))
	for i, currency := range currencies {
		sum, err := banking.SumAmounts(amounts[currency])
		if err != nil {
			return nil, err
		}
		totals[i] = CurrencyTotal{Currency: currency, Amount: sum}
	}
	return totals, nil
}

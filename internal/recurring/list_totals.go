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

// monthSummary returns the three month totals: to pay, paid (spent), and the
// month as a whole (spent plus to pay).
func (m month) monthSummary() ([]ListTotal, error) {
	toPay, err := totalsOf(m.toPay)
	if err != nil {
		return nil, err
	}
	paid, err := totalsOf(m.spent)
	if err != nil {
		return nil, err
	}
	whole, err := totalsOf(slices.Concat(m.spent, m.toPay))
	if err != nil {
		return nil, err
	}
	return []ListTotal{{TotalToPay, toPay}, {TotalPaid, paid}, {TotalMonth, whole}}, nil
}

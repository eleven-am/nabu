package recurring

import "sort"

type payeeCurrency struct {
	payeeKey string
	currency string
}

func payeeOf(charge Charge) payeeCurrency {
	return payeeCurrency{payeeKey: charge.PayeeKey, currency: NormalizeCurrency(charge.Currency)}
}

type payeeHistory struct {
	payee     payeeCurrency
	positions []int
	paid      []Charge
}

func historyOf(charges []Charge, payee payeeCurrency) payeeHistory {
	history := payeeHistory{payee: payee}
	for position, charge := range charges {
		if charge.Counts() && payeeOf(charge) == payee {
			history.add(position, charge)
		}
	}
	return history.byDate()
}

func unclaimedHistories(charges []Charge, claimed []bool) []payeeHistory {
	grouped := make(map[payeeCurrency]*payeeHistory)
	var order []payeeCurrency
	for position, charge := range charges {
		if !charge.Counts() || claimed[position] {
			continue
		}
		payee := payeeOf(charge)
		if grouped[payee] == nil {
			grouped[payee] = &payeeHistory{payee: payee}
			order = append(order, payee)
		}
		grouped[payee].add(position, charge)
	}
	histories := make([]payeeHistory, len(order))
	for i, payee := range order {
		histories[i] = grouped[payee].byDate()
	}
	return histories
}

func (h *payeeHistory) add(position int, charge Charge) {
	h.positions = append(h.positions, position)
	h.paid = append(h.paid, charge)
}

func (h payeeHistory) byDate() payeeHistory {
	order := make([]int, len(h.paid))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return h.day(order[a]) < h.day(order[b]) })
	sorted := payeeHistory{payee: h.payee, positions: make([]int, len(order)), paid: make([]Charge, len(order))}
	for i, at := range order {
		sorted.positions[i], sorted.paid[i] = h.positions[at], h.paid[at]
	}
	return sorted
}

func (h payeeHistory) day(at int) int64 {
	return dayNumber(h.paid[at].BookedOn)
}

func (h payeeHistory) find(anchor Anchor) (int, bool) {
	for at, charge := range h.paid {
		if anchor.is(charge) {
			return at, true
		}
	}
	return 0, false
}

func (h payeeHistory) everyPayment() []bool {
	available := make([]bool, len(h.paid))
	for i := range available {
		available[i] = true
	}
	return available
}

func (h payeeHistory) unclaimed(claimed []bool) []bool {
	available := make([]bool, len(h.paid))
	for i, position := range h.positions {
		available[i] = !claimed[position]
	}
	return available
}

func (h payeeHistory) positionsOf(members []int) []int {
	positions := make([]int, len(members))
	for i, member := range members {
		positions[i] = h.positions[member]
	}
	return positions
}

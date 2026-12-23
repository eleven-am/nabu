package recurring

import "sort"

// payeeCurrency identifies one payee paid in one currency; series never mix currencies.
type payeeCurrency struct {
	payeeKey string
	currency string
}

// payeeOf returns the payee and normalized currency a charge belongs to.
func payeeOf(charge Charge) payeeCurrency {
	return payeeCurrency{payeeKey: charge.PayeeKey, currency: NormalizeCurrency(charge.Currency)}
}

// payeeHistory is the counted payments of one payee and currency in date order.
// positions holds each payment's index in the original charges slice.
type payeeHistory struct {
	payee     payeeCurrency
	positions []int
	paid      []Charge
}

// historyOf collects the counted payments of one payee and currency, oldest first.
func historyOf(charges []Charge, payee payeeCurrency) payeeHistory {
	history := payeeHistory{payee: payee}
	for position, charge := range charges {
		if charge.Counts() && payeeOf(charge) == payee {
			history.add(position, charge)
		}
	}
	return history.byDate()
}

// unclaimedHistories groups the counted, unclaimed payments by payee and
// currency, each group ordered by date, groups in order of first appearance.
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

// byDate returns a copy of the history ordered oldest first, stable for equal days.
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

// find returns the index of the payment matching the anchor's date and amount.
func (h payeeHistory) find(anchor Anchor) (int, bool) {
	for at, charge := range h.paid {
		if anchor.is(charge) {
			return at, true
		}
	}
	return 0, false
}

// everyPayment returns an availability mask with every payment available.
func (h payeeHistory) everyPayment() []bool {
	available := make([]bool, len(h.paid))
	for i := range available {
		available[i] = true
	}
	return available
}

// unclaimed returns an availability mask that excludes payments claimed by a marked series.
func (h payeeHistory) unclaimed(claimed []bool) []bool {
	available := make([]bool, len(h.paid))
	for i, position := range h.positions {
		available[i] = !claimed[position]
	}
	return available
}

// positionsOf translates history indexes to positions in the original charges.
func (h payeeHistory) positionsOf(members []int) []int {
	positions := make([]int, len(members))
	for i, member := range members {
		positions[i] = h.positions[member]
	}
	return positions
}

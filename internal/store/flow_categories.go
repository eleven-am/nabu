package store

import "github.com/eleven-am/golem/go/golem"

// countedPurchases matches purchase events that count towards totals.
func countedPurchases() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventPurchase))
}

// countedRefunds matches refund events that count towards totals.
func countedRefunds() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventRefund))
}

// bookedMoves matches booked move events, whether or not they count.
func bookedMoves() golem.Predicate[Event] {
	return golem.And(Events.Kind.Eq(EventMove), Events.Status.Eq(RecordBooked))
}

// countedIncome matches income events that count towards totals.
func countedIncome() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventIncome))
}

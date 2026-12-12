package store

import "github.com/eleven-am/golem/go/golem"

func countedPurchases() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventPurchase))
}

func countedRefunds() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventRefund))
}

func bookedMoves() golem.Predicate[Event] {
	return golem.And(Events.Kind.Eq(EventMove), Events.Status.Eq(RecordBooked))
}

func countedIncome() golem.Predicate[Event] {
	return golem.And(CountedEvents(), Events.Kind.Eq(EventIncome))
}

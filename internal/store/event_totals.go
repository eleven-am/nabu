package store

import (
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

// CountedEvents selects the events that count toward spend and received totals.
func CountedEvents() golem.Predicate[Event] {
	return Events.Counted.Eq(true)
}

// eventFlow is what an event adds to the totals: whether it counts, the amount
// spent and the amount received.
type eventFlow struct {
	counted  bool
	spend    ledger.Amount
	received ledger.Amount
}

// flowOf returns the flow of an event, none for a duplicate copy.
func flowOf(row eventRow) eventFlow {
	if row.duplicateCopy {
		return eventFlow{}
	}
	return ownFlowOf(row)
}

// withheldAsCopy reports whether the event is held back from the totals only
// because it is a copy of another: it is a copy and would otherwise count.
func withheldAsCopy(row eventRow, isCopy bool) bool {
	return isCopy && ownFlowOf(row).counted
}

// ownFlowOf returns the flow an event has by itself: only booked events not
// doubted to be a move count, purchases as spend, refunds as negative spend and
// income as received.
func ownFlowOf(row eventRow) eventFlow {
	if row.status != RecordBooked || row.doubt == DoubtPossibleMove {
		return eventFlow{}
	}
	switch row.kind {
	case EventPurchase:
		return eventFlow{counted: true, spend: row.amount}
	case EventRefund:
		return eventFlow{counted: true, spend: -row.amount}
	case EventIncome:
		return eventFlow{counted: true, received: row.amount}
	default:
		return eventFlow{}
	}
}

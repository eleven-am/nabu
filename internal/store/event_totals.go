package store

import (
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

func CountedEvents() golem.Predicate[Event] {
	return Events.Counted.Eq(true)
}

type eventFlow struct {
	counted  bool
	spend    ledger.Amount
	received ledger.Amount
}

func flowOf(row eventRow) eventFlow {
	if row.duplicateCopy {
		return eventFlow{}
	}
	return ownFlowOf(row)
}

func withheldAsCopy(row eventRow, isCopy bool) bool {
	return isCopy && ownFlowOf(row).counted
}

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

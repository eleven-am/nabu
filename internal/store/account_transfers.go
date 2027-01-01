package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

// EventShownDirectionArgs is the argument of the Event shownDirection field:
// the account whose point of view the direction is shown from.
type EventShownDirectionArgs struct {
	// Account selects the account from whose perspective direction is shown.
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

// ShownDirection is the value of the Event shownDirection field: the direction
// an event has when seen from the viewed account.
type ShownDirection struct {
	// Direction is the direction from the selected account’s perspective.
	Direction Direction `golem:"graphql=direction"`
}

// moveRole says which side of a move between two accounts the viewed account is.
type moveRole int

const (
	movedFrom moveRole = iota
	movedCounter
)

// seen returns the direction as the viewed account sees it: unchanged for the
// source side of a move, reversed for the counter side.
func (role moveRole) seen(direction Direction) Direction {
	if role == movedCounter {
		return direction.opposite()
	}
	return direction
}

// moveRoleOf returns which side of the event the account is on and whether it is
// on either side. The second result is false when the event does not touch the
// account.
func moveRoleOf(row golem.Row[Event], account golem.UUID) (moveRole, bool) {
	if own, _ := golem.Value(row, Events.AccountID).Get(); own == account {
		return movedFrom, true
	}
	if counter, ok := golem.Value(row, Events.CounterAccountID).Get(); ok && counter == account {
		return movedCounter, true
	}
	return movedFrom, false
}

// moveSide is one way a move can touch an account, with the events it selects, the
// amount to total, and the role the account plays there.
type moveSide struct {
	of    golem.Predicate[Event]
	total golem.Measure[Event, golem.ExactDecimal]
	role  moveRole
}

// moveSidesOf lists the three ways a move touches an account in a currency: as
// the source in that currency, as the counter side whose counter currency matches,
// and as the counter side of a move that carries no counter currency and so uses
// the event currency.
func moveSidesOf(account golem.UUID, currency string) []moveSide {
	countered := Events.CounterAccountID.Eq(account)
	return []moveSide{
		{of: golem.And(Events.AccountID.Eq(account), Events.Currency.Eq(currency)), total: Events.Amount.Sum()},
		{of: golem.And(countered, Events.CounterCurrency.Eq(currency)), total: Events.CounterAmount.Sum(), role: movedCounter},
		{of: golem.And(countered, Events.CounterCurrency.IsNull(), Events.Currency.Eq(currency)), total: Events.Amount.Sum(), role: movedCounter},
	}
}

// ShownDirection resolves the Event shownDirection field. A non-move event shows
// its own direction. A move shows the direction from the viewed account's side,
// reversed for the counter side. It returns nil when no account is viewed or the
// move does not touch it, and errIncompleteRow when the kind or direction was not
// selected.
func (Event) ShownDirection(_ context.Context, row golem.Row[Event], args EventShownDirectionArgs) (*ShownDirection, error) {
	kind, hasKind := golem.Value(row, Events.Kind).Get()
	direction, hasDirection := golem.Value(row, Events.Direction).Get()
	if !hasKind || !hasDirection {
		return nil, errIncompleteRow
	}
	if kind != EventMove {
		return &ShownDirection{Direction: direction}, nil
	}
	account, viewed := args.Account.Get()
	if !viewed {
		return nil, nil
	}
	role, onAccount := moveRoleOf(row, account)
	if !onAccount {
		return nil, nil
	}
	return &ShownDirection{Direction: role.seen(direction)}, nil
}

// accountTransferSums totals the booked moves of an account in a currency and
// date range, grouped as args describes, in the direction the account sees them.
// Moves counted on the source and counter sides are merged into one list of
// sums marked as transfers.
func accountTransferSums(ctx context.Context, caller *Caller[Principal], account golem.UUID, args FlowTotalsArgs) ([]flowSum, error) {
	shape := flowShape{operation: flowTotalsOperation, by: args.By, groups: maxFlowGroups}
	moved := golem.And(bookedMoves(), eventsOfAccount(account), Events.Date.GTE(args.From), Events.Date.LTE(args.To))
	var sums []flowSum
	for _, side := range moveSidesOf(account, args.Currency) {
		for _, direction := range []Direction{DirectionDebit, DirectionCredit} {
			sided, err := transferSums(ctx, caller, golem.And(moved, side.of, Events.Direction.Eq(direction)), shape, side.total, side.role.seen(direction))
			if err != nil {
				return nil, err
			}
			sums = append(sums, sided...)
		}
	}
	return mergedFlowSums(sums)
}

// transferSums returns the flow sums of the matching events, each marked as a
// transfer and given the shown direction.
func transferSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape, total golem.Measure[Event, golem.ExactDecimal], direction Direction) ([]flowSum, error) {
	sums, err := flowSums(ctx, caller, where, shape, total, direction)
	for i := range sums {
		sums[i].transfer = true
	}
	return sums, err
}

// mergedFlowSums combines sums that share a group key and direction by adding
// their amounts and counts, marks each result as a transfer and sorts them. It
// returns the error of the amount addition.
func mergedFlowSums(sums []flowSum) ([]flowSum, error) {
	type slot struct {
		key       flowKey
		direction Direction
	}
	var order []slot
	amounts := map[slot][]golem.Decimal{}
	counts := map[slot]int32{}
	for _, sum := range sums {
		at := slot{key: sum.key, direction: sum.direction}
		if _, seen := amounts[at]; !seen {
			order = append(order, at)
		}
		amounts[at] = append(amounts[at], sum.total)
		counts[at] += sum.count
	}
	merged := make([]flowSum, 0, len(order))
	for _, at := range order {
		total, err := banking.SumAmounts(amounts[at])
		if err != nil {
			return nil, err
		}
		merged = append(merged, flowSum{key: at.key, direction: at.direction, transfer: true, total: total, count: counts[at]})
	}
	sortFlowSums(merged)
	return merged, nil
}

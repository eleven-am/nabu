package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

type EventShownDirectionArgs struct {
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

type ShownDirection struct {
	Direction Direction `golem:"graphql=direction"`
}

type moveRole int

const (
	movedFrom moveRole = iota
	movedCounter
)

func (role moveRole) seen(direction Direction) Direction {
	if role == movedCounter {
		return direction.opposite()
	}
	return direction
}

func moveRoleOf(row golem.Row[Event], account golem.UUID) (moveRole, bool) {
	if own, _ := golem.Value(row, Events.AccountID).Get(); own == account {
		return movedFrom, true
	}
	if counter, ok := golem.Value(row, Events.CounterAccountID).Get(); ok && counter == account {
		return movedCounter, true
	}
	return movedFrom, false
}

type moveSide struct {
	of    golem.Predicate[Event]
	total golem.Measure[Event, golem.ExactDecimal]
	role  moveRole
}

func moveSidesOf(account golem.UUID, currency string) []moveSide {
	countered := Events.CounterAccountID.Eq(account)
	return []moveSide{
		{of: golem.And(Events.AccountID.Eq(account), Events.Currency.Eq(currency)), total: Events.Amount.Sum()},
		{of: golem.And(countered, Events.CounterCurrency.Eq(currency)), total: Events.CounterAmount.Sum(), role: movedCounter},
		{of: golem.And(countered, Events.CounterCurrency.IsNull(), Events.Currency.Eq(currency)), total: Events.Amount.Sum(), role: movedCounter},
	}
}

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

func transferSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape, total golem.Measure[Event, golem.ExactDecimal], direction Direction) ([]flowSum, error) {
	sums, err := flowSums(ctx, caller, where, shape, total, direction)
	for i := range sums {
		sums[i].transfer = true
	}
	return sums, err
}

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

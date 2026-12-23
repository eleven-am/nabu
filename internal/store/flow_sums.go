package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

type flowKey struct {
	bucket      golem.Date
	bucketed    bool
	currency    string
	category    golem.UUID
	categorised bool
}

type flowSum struct {
	key       flowKey
	direction Direction
	transfer  bool
	total     golem.Decimal
	count     int32
}

type flowShape struct {
	operation  string
	by         FlowBucket
	byCategory bool
	groups     int
}

func (shape flowShape) refuseOverbroad() error {
	message := fmt.Sprintf("the period spans more than %d groups of totals; choose a shorter period or a wider bucket", shape.groups)
	return refusal{"INVALID_PERIOD", shape.operation, "to", message}.err(nil)
}

func (shape flowShape) dimensions() ([]golem.LocalGroupDimension[Event], error) {
	bucket, err := flowBucketDimension(shape.by)
	if err != nil {
		return nil, err
	}
	var dimensions []golem.LocalGroupDimension[Event]
	if bucket != nil {
		dimensions = append(dimensions, bucket)
	}
	dimensions = append(dimensions, Events.Currency.Dimension())
	if shape.byCategory {
		dimensions = append(dimensions, Events.CategoryID.Dimension())
	}
	return dimensions, nil
}

func (shape flowShape) keyOf(group golem.GroupRow[Event]) (flowKey, error) {
	currency, hasCurrency := golem.GroupValue(group, Events.Currency.Dimension()).Get()
	if !hasCurrency {
		return flowKey{}, errIncompleteSummaryGroup
	}
	key := flowKey{currency: currency}
	key.bucket, key.bucketed = bucketOf(group, shape.by)
	if shape.byCategory {
		category := golem.GroupValue(group, Events.CategoryID.Dimension())
		if !category.IsSelected() {
			return flowKey{}, errIncompleteSummaryGroup
		}
		key.category, key.categorised = category.Get()
	}
	return key, nil
}

func incomeSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape) ([]flowSum, error) {
	return flowSums(ctx, caller, golem.And(where, countedIncome()), shape, Events.Received.Sum(), DirectionCredit)
}

func spendingSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape) ([]flowSum, error) {
	return flowSums(ctx, caller, golem.And(where, golem.Or(countedPurchases(), countedRefunds())), shape, Events.Spend.Sum(), DirectionDebit)
}

func flowSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape, total golem.Measure[Event, golem.ExactDecimal], direction Direction) ([]flowSum, error) {
	dimensions, err := shape.dimensions()
	if err != nil {
		return nil, err
	}
	groups, err := caller.Events.GroupBy(ctx, Events.GroupBy(
		Events.GroupWhere(where),
		Events.GroupDimensions(dimensions[0], dimensions[1:]...),
		Events.GroupMeasures(total, Events.CountAll()),
		Events.GroupTake(shape.groups+1),
	))
	if err != nil {
		return nil, err
	}
	if len(groups) > shape.groups {
		return nil, shape.refuseOverbroad()
	}
	sums := make([]flowSum, 0, len(groups))
	for _, group := range groups {
		key, err := shape.keyOf(group)
		if err != nil {
			return nil, err
		}
		sum, count, err := measuresOf(group, total)
		if err != nil {
			return nil, err
		}
		sums = append(sums, flowSum{key: key, direction: direction, total: sum, count: count})
	}
	sortFlowSums(sums)
	return sums, nil
}

func measuresOf(group golem.GroupRow[Event], total golem.Measure[Event, golem.ExactDecimal]) (golem.Decimal, int32, error) {
	sum, hasSum := golem.GroupValue(group, total).Get()
	count, hasCount := golem.GroupValue(group, Events.CountAll()).Get()
	if !hasSum || !hasCount {
		return golem.Decimal{}, 0, errIncompleteSummaryGroup
	}
	decimal, exact := sum.Decimal()
	if !exact {
		return golem.Decimal{}, 0, fmt.Errorf("flow total %q is not a decimal", sum)
	}
	return decimal, int32(count), nil
}

func sortFlowSums(sums []flowSum) {
	slices.SortFunc(sums, func(a, b flowSum) int {
		return cmp.Or(
			cmp.Compare(a.key.bucket.String(), b.key.bucket.String()),
			cmp.Compare(a.key.currency, b.key.currency),
			cmp.Compare(a.key.category.String(), b.key.category.String()),
			cmp.Compare(a.direction, b.direction),
		)
	})
}

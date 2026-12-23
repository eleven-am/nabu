package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// flowKey identifies a total: its bucket date when the totals are bucketed, its currency and, when the
// totals are by category, its category, where categorised is false for events without one.
type flowKey struct {
	bucket      golem.Date
	bucketed    bool
	currency    string
	category    golem.UUID
	categorised bool
}

// flowSum is the total of one direction for one flowKey, with the number of events in it.
type flowSum struct {
	key       flowKey
	direction Direction
	transfer  bool
	total     golem.Decimal
	count     int32
}

// flowShape is how a flow query groups its totals: by bucket, optionally by category, and always by
// currency. operation names the operation for refusals and groups is the most groups a query may
// return.
type flowShape struct {
	operation  string
	by         FlowBucket
	byCategory bool
	groups     int
}

// refuseOverbroad returns the INVALID_PERIOD refusal, on the field "to", for a period that spans more
// groups than the shape allows.
func (shape flowShape) refuseOverbroad() error {
	message := fmt.Sprintf("the period spans more than %d groups of totals; choose a shorter period or a wider bucket", shape.groups)
	return refusal{"INVALID_PERIOD", shape.operation, "to", message}.err(nil)
}

// dimensions returns the grouping dimensions: the bucket if any, the currency, and the category when
// grouping by category. It fails for an unknown bucket.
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

// keyOf reads the flowKey of a group row, failing with errIncompleteSummaryGroup when the currency, or
// the category when grouped by it, was not selected.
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

// incomeSums totals the money received by the counted income events matching where, as credits. See
// flowSums.
func incomeSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape) ([]flowSum, error) {
	return flowSums(ctx, caller, golem.And(where, countedIncome()), shape, Events.Received.Sum(), DirectionCredit)
}

// spendingSums totals the spend of the counted purchases and refunds matching where, as debits. See
// flowSums.
func spendingSums(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape) ([]flowSum, error) {
	return flowSums(ctx, caller, golem.And(where, golem.Or(countedPurchases(), countedRefunds())), shape, Events.Spend.Sum(), DirectionDebit)
}

// flowSums sums total over the caller's events matching where, grouped by shape, and returns the sums
// in the order of sortFlowSums. It asks for one group more than the shape allows and refuses the query
// with INVALID_PERIOD when more than shape.groups come back. It fails when a group or its total is incomplete or not an
// exact decimal.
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

// measuresOf reads the total and the event count of a group row, failing with
// errIncompleteSummaryGroup when either is missing and with an error when the total is not an exact
// decimal.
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

// sortFlowSums orders sums by bucket, currency, category and direction.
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

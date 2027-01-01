package store

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

const (
	maxFlowGroups           = 2 * 400
	flowTotalsOperation     = "flowTotals"
	monthTotalsOperation    = "monthTotals"
	categoryTotalsOperation = "categoryTotals"
)

// FlowBucket is the size of the time bucket totals are split into.
type FlowBucket string

const (
	// FlowBucketNone asks for a single total over the whole period.
	FlowBucketNone FlowBucket = "none"
	// FlowBucketDay splits totals by day.
	FlowBucketDay FlowBucket = "day"
	// FlowBucketWeek splits totals by week.
	FlowBucketWeek FlowBucket = "week"
	// FlowBucketMonth splits totals by month.
	FlowBucketMonth FlowBucket = "month"
)

// GolemEnum registers FlowBucket as the GraphQL enum with the values "none", "day", "week"
// and "month".
func (FlowBucket) GolemEnum() golem.EnumSpec[FlowBucket] {
	return golem.DefineEnum(
		golem.EnumValue(FlowBucketNone, golem.GraphQLValue("none")),
		golem.EnumValue(FlowBucketDay, golem.GraphQLValue("day")),
		golem.EnumValue(FlowBucketWeek, golem.GraphQLValue("week")),
		golem.EnumValue(FlowBucketMonth, golem.GraphQLValue("month")),
	)
}

// FlowTotals returns the calling user's income and spending in args.Currency between
// args.From and args.To, one total per direction and per bucket of args.By. With an
// account it covers only that account's events and adds the transfers that moved money
// into or out of it, marked as transfers. At most 800 groups are read. It only reads,
// through the Principal caller.
func FlowTotals(ctx context.Context, caller *Caller[Principal], args FlowTotalsArgs) ([]FlowTotal, error) {
	period := golem.And(Events.Currency.Eq(args.Currency), Events.Date.GTE(args.From), Events.Date.LTE(args.To))
	shape := flowShape{operation: flowTotalsOperation, by: args.By, groups: maxFlowGroups}
	account, ofAccount := args.Account.Get()
	if !ofAccount {
		sums, err := incomeAndSpending(ctx, caller, period, shape)
		return flowTotalsOf(sums), err
	}
	sums, err := incomeAndSpending(ctx, caller, golem.And(period, eventsOfAccount(account)), shape)
	if err != nil {
		return nil, err
	}
	moved, err := accountTransferSums(ctx, caller, account, args)
	if err != nil {
		return nil, err
	}
	return flowTotalsOf(slices.Concat(sums, moved)), nil
}

func incomeAndSpending(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], shape flowShape) ([]flowSum, error) {
	received, err := incomeSums(ctx, caller, where, shape)
	if err != nil {
		return nil, err
	}
	spent, err := spendingSums(ctx, caller, where, shape)
	if err != nil {
		return nil, err
	}
	return slices.Concat(received, spent), nil
}

func flowTotalsOf(sums []flowSum) []FlowTotal {
	totals := make([]FlowTotal, len(sums))
	for i, sum := range sums {
		totals[i] = FlowTotal{Direction: sum.direction, Total: sum.total, Transfer: sum.transfer}
		if sum.key.bucketed {
			totals[i].Bucket = &sum.key.bucket
		}
	}
	return totals
}

// MonthTotals returns the amounts spent and received per month and currency for the events
// matching the transaction feed filter in args, newest month first. A direction filter
// leaves the other figure nil. A filter that cannot be built is returned as the error. It
// only reads, through the Principal caller.
func MonthTotals(ctx context.Context, caller *Caller[Principal], args TransactionFeedArgs) ([]MonthTotal, error) {
	filter, err := TransactionFeedFilter(ctx, caller, args)
	if err != nil {
		return nil, err
	}
	shown := monthFiguresFor(args.Direction)
	byMonth := flowShape{operation: monthTotalsOperation, by: FlowBucketMonth, groups: maxFlowGroups}
	var sums []flowSum
	if shown.received {
		received, err := incomeSums(ctx, caller, filter, byMonth)
		if err != nil {
			return nil, err
		}
		sums = append(sums, received...)
	}
	if shown.spent {
		spent, err := spendingSums(ctx, caller, filter, byMonth)
		if err != nil {
			return nil, err
		}
		sums = append(sums, spent...)
	}
	return monthTotalsOf(sums, shown)
}

type monthFigures struct {
	spent    bool
	received bool
}

func monthFiguresFor(direction golem.InputValue[Direction]) monthFigures {
	chosen, filtered := direction.Get()
	return monthFigures{
		spent:    !filtered || chosen == DirectionDebit,
		received: !filtered || chosen == DirectionCredit,
	}
}

func (shown monthFigures) emptyMonth(month golem.Date, currency string) MonthTotal {
	total := MonthTotal{Month: month, Currency: currency}
	if shown.spent {
		total.Spent = &golem.Decimal{}
	}
	if shown.received {
		total.Received = &golem.Decimal{}
	}
	return total
}

func monthTotalsOf(sums []flowSum, shown monthFigures) ([]MonthTotal, error) {
	totals := make([]MonthTotal, 0, len(sums))
	positions := make(map[flowKey]int, len(sums))
	for _, sum := range sums {
		if !sum.key.bucketed {
			return nil, errIncompleteSummaryGroup
		}
		at, seen := positions[sum.key]
		if !seen {
			at = len(totals)
			positions[sum.key] = at
			totals = append(totals, shown.emptyMonth(sum.key.bucket, sum.key.currency))
		}
		if sum.direction == DirectionCredit {
			totals[at].Received = &sum.total
		} else {
			totals[at].Spent = &sum.total
		}
	}
	slices.SortFunc(totals, func(a, b MonthTotal) int {
		return cmp.Or(cmp.Compare(b.Month.String(), a.Month.String()), cmp.Compare(a.Currency, b.Currency))
	})
	return totals, nil
}

// CategorySpending is a period's spending split by category. Categories is largest first,
// with a nil category for uncategorised spending. Coverage is the whole percentage of the
// spending that is categorised, and is nil when there was no spending.
type CategorySpending struct {
	// Categories lists the spending totals by category in descending order.
	Categories []CategoryTotal `golem:"graphql=categories"`
	// Coverage is the percentage of spending assigned to a category.
	Coverage *int32 `golem:"graphql=coverage"`
}

// CategoryTotals returns the calling user's spending in args.Currency between args.From
// and args.To per category, largest first, and the percentage of spending that is
// categorised. A category that is not readable is an error. It only reads, through the
// Principal caller.
func CategoryTotals(ctx context.Context, caller *Caller[Principal], args CategoryTotalsArgs) (CategorySpending, error) {
	period := golem.And(Events.Currency.Eq(args.Currency), Events.Date.GTE(args.From), Events.Date.LTE(args.To))
	spent, err := spendingSums(ctx, caller, period, flowShape{operation: categoryTotalsOperation, by: FlowBucketNone, byCategory: true, groups: maxFlowGroups})
	if err != nil {
		return CategorySpending{}, err
	}
	categories, err := categoryRowsOf(ctx, caller, spent)
	if err != nil {
		return CategorySpending{}, err
	}
	totals, err := categoryTotalsOf(spent, categories)
	if err != nil {
		return CategorySpending{}, err
	}
	return categorySpendingOf(totals)
}

func categorySpendingOf(totals []CategoryTotal) (CategorySpending, error) {
	largestFirst, err := byLargestTotal(totals)
	if err != nil {
		return CategorySpending{}, err
	}
	coverage, err := categorisedShare(totals)
	if err != nil {
		return CategorySpending{}, err
	}
	return CategorySpending{Categories: largestFirst, Coverage: coverage}, nil
}

func byLargestTotal(totals []CategoryTotal) ([]CategoryTotal, error) {
	type measured struct {
		total  CategoryTotal
		amount *big.Rat
	}
	lines := make([]measured, len(totals))
	for i, total := range totals {
		amount, err := ratOf(total.Total)
		if err != nil {
			return nil, err
		}
		lines[i] = measured{total: total, amount: amount}
	}
	slices.SortStableFunc(lines, func(a, b measured) int { return b.amount.Cmp(a.amount) })
	sorted := make([]CategoryTotal, len(lines))
	for i, line := range lines {
		sorted[i] = line.total
	}
	return sorted, nil
}

func categorisedShare(totals []CategoryTotal) (*int32, error) {
	var all, categorised []golem.Decimal
	for _, total := range totals {
		all = append(all, total.Total)
		if total.Category != nil {
			categorised = append(categorised, total.Total)
		}
	}
	spending, err := ratSum(all)
	if err != nil || spending.Sign() <= 0 {
		return nil, err
	}
	filed, err := ratSum(categorised)
	if err != nil {
		return nil, err
	}
	percent := new(big.Rat).Mul(new(big.Rat).Quo(filed, spending), big.NewRat(100, 1))
	share := int32(max(0, min(100, new(big.Int).Quo(percent.Num(), percent.Denom()).Int64())))
	return &share, nil
}

func ratSum(amounts []golem.Decimal) (*big.Rat, error) {
	sum, err := banking.SumAmounts(amounts)
	if err != nil {
		return nil, err
	}
	return ratOf(sum)
}

func ratOf(amount golem.Decimal) (*big.Rat, error) {
	rat, ok := new(big.Rat).SetString(amount.String())
	if !ok {
		return nil, fmt.Errorf("amount %q is not a decimal", amount)
	}
	return rat, nil
}

// WatchOwnCategoryTotalEvents is the live-query scope for CategoryTotals' events: all of
// the actor's events. It never fails.
func WatchOwnCategoryTotalEvents(_ context.Context, actor Actor, _ CategoryTotalsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnCategoryTotalCategories is the live-query scope for CategoryTotals' categories:
// all of the actor's categories. It never fails.
func WatchOwnCategoryTotalCategories(_ context.Context, actor Actor, _ CategoryTotalsArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func flowBucketDimension(by FlowBucket) (golem.LocalGroupDimension[Event], error) {
	switch by {
	case FlowBucketNone:
		return nil, nil
	case FlowBucketDay:
		return Events.Date.Dimension(), nil
	case FlowBucketWeek:
		return Events.Week.Dimension(), nil
	case FlowBucketMonth:
		return Events.Month.Dimension(), nil
	}
	return nil, fmt.Errorf("unknown flow bucket %q", by)
}

func bucketOf(group golem.GroupRow[Event], by FlowBucket) (golem.Date, bool) {
	switch by {
	case FlowBucketDay:
		return golem.GroupValue(group, Events.Date.Dimension()).Get()
	case FlowBucketWeek:
		return golem.GroupValue(group, Events.Week.Dimension()).Get()
	case FlowBucketMonth:
		return golem.GroupValue(group, Events.Month.Dimension()).Get()
	}
	return golem.Date{}, false
}

// WatchOwnFlowEvents is the live-query scope for FlowTotals' events: all of the actor's
// events. It never fails.
func WatchOwnFlowEvents(_ context.Context, actor Actor, _ FlowTotalsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnFlowRecords is the live-query scope for FlowTotals' records: all of the actor's
// records. It never fails.
func WatchOwnFlowRecords(_ context.Context, actor Actor, _ FlowTotalsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

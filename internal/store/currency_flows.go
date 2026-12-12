package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

type currencyFlowGroup struct {
	currency string
	month    golem.Date
	count    int32
	paid     golem.Decimal
	received golem.Decimal
	first    golem.Date
	last     golem.Date
}

func currencyFlowGroups(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event], byMonth bool) ([]currencyFlowGroup, error) {
	currency := Events.Currency.Dimension()
	month := Events.Month.Dimension()
	dimensions := []golem.LocalGroupDimension[Event]{currency}
	order := []golem.GroupOrder[Event]{currency.Asc()}
	if byMonth {
		dimensions = []golem.LocalGroupDimension[Event]{month, currency}
		order = []golem.GroupOrder[Event]{month.Asc(), currency.Asc()}
	}
	groups, err := allGroups(ctx, caller.Events,
		Events.GroupWhere(where),
		Events.GroupDimensions(dimensions[0], dimensions[1:]...),
		Events.GroupMeasures(Events.Spend.Sum(), Events.Received.Sum(), Events.CountAll(), Events.Date.Min(), Events.Date.Max()),
		Events.GroupOrderBy(order[0], order[1:]...),
	)
	if err != nil {
		return nil, err
	}
	flows := make([]currencyFlowGroup, len(groups))
	for i, group := range groups {
		if flows[i], err = currencyFlowGroupOf(group, byMonth); err != nil {
			return nil, err
		}
	}
	return flows, nil
}

func currencyFlowGroupOf(group golem.GroupRow[Event], byMonth bool) (currencyFlowGroup, error) {
	currency, hasCurrency := golem.GroupValue(group, Events.Currency.Dimension()).Get()
	paid, hasPaid := golem.GroupValue(group, Events.Spend.Sum()).Get()
	received, hasReceived := golem.GroupValue(group, Events.Received.Sum()).Get()
	count, hasCount := golem.GroupValue(group, Events.CountAll()).Get()
	first, hasFirst := golem.GroupValue(group, Events.Date.Min()).Get()
	last, hasLast := golem.GroupValue(group, Events.Date.Max()).Get()
	if !hasCurrency || !hasPaid || !hasReceived || !hasCount || !hasFirst || !hasLast {
		return currencyFlowGroup{}, errIncompleteSummaryGroup
	}
	flow := currencyFlowGroup{currency: currency, count: int32(count), first: first, last: last}
	var exactPaid, exactReceived bool
	flow.paid, exactPaid = paid.Decimal()
	flow.received, exactReceived = received.Decimal()
	if !exactPaid || !exactReceived {
		return currencyFlowGroup{}, errIncompleteSummaryGroup
	}
	if byMonth {
		month, hasMonth := golem.GroupValue(group, Events.Month.Dimension()).Get()
		if !hasMonth {
			return currencyFlowGroup{}, errIncompleteSummaryGroup
		}
		flow.month = month
	}
	return flow, nil
}

type flowSpan struct {
	count int32
	first golem.Date
	last  golem.Date
}

func flowSpanOf(groups []currencyFlowGroup) (flowSpan, bool) {
	if len(groups) == 0 {
		return flowSpan{}, false
	}
	span := flowSpan{first: groups[0].first, last: groups[0].last}
	for _, group := range groups {
		span.count += group.count
		if group.first.String() < span.first.String() {
			span.first = group.first
		}
		if group.last.String() > span.last.String() {
			span.last = group.last
		}
	}
	return span, true
}

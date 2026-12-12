package store

import (
	"context"
	"errors"
	"strings"

	"github.com/eleven-am/golem/go/golem"
	golemruntime "github.com/eleven-am/golem/go/runtime"
)

var errNoLiveOperation = errors.New("no operation declares the requested invalidation dependency")

func OpenRecurringListInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnRecurringSeries")
}

func OpenRecurringPaymentsInvalidations(ctx context.Context, caller *Caller[Principal], seriesID golem.UUID) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchSeriesOfPayments", map[string]any{"seriesId": seriesID})
}

func OpenTransactionFeedInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnFeedEvents")
}

func OpenUpcomingBillsInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchUpcomingSeries")
}

func OpenBalanceTrendInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	from, err := golem.NewDate(2026, 12, 1)
	if err != nil {
		return nil, err
	}
	to, err := golem.NewDate(2026, 12, 31)
	if err != nil {
		return nil, err
	}
	return openInvalidationsWith(ctx, caller, "WatchTrendBalances", map[string]any{"from": from, "to": to, "step": string(FlowBucketDay)})
}

func OpenUncategorisedPayeesInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnReviewEvents")
}

func OpenSimilarPayeesInvalidations(ctx context.Context, caller *Caller[Principal], payeeKey string) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchOwnSimilarEvents", map[string]any{"payeeKey": payeeKey})
}

func OpenEventsToCheckInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnEventsToCheck")
}

func OpenMonthlyHistoryInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchOwnHistoryEvents", map[string]any{"months": int32(12)})
}

func OpenMonthlySummaryInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, "WatchOwnMonthEvents", map[string]any{"year": int32(2026), "month": int32(11)})
}

func OpenFlowTotalsInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	from, err := golem.NewDate(2026, 11, 1)
	if err != nil {
		return nil, err
	}
	to, err := golem.NewDate(2026, 11, 30)
	if err != nil {
		return nil, err
	}
	return openInvalidationsWith(ctx, caller, "WatchOwnFlowEvents", map[string]any{"by": string(FlowBucketDay), "currency": "EUR", "from": from, "to": to})
}

func OpenHoldingsInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnHoldingAccounts")
}

func OpenAttentionInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnAttentionSessions")
}

func openInvalidations(ctx context.Context, caller *Caller[Principal], binderName string) (golem.InvalidationStream, error) {
	return openInvalidationsWith(ctx, caller, binderName, map[string]any{})
}

func openInvalidationsWith(ctx context.Context, caller *Caller[Principal], binderName string, arguments map[string]any) (golem.InvalidationStream, error) {
	bindings, err := GolemGeneratedApplicationBindings()
	if err != nil {
		return nil, err
	}
	for _, identity := range bindings.InvalidationInventory() {
		if strings.HasSuffix(identity.BinderName, "."+binderName) {
			return golemruntime.CallerInvalidations(ctx, caller.runtime, identity.OperationID, arguments)
		}
	}
	return nil, errNoLiveOperation
}

func OpenAlertsInvalidations(ctx context.Context, caller *Caller[Principal]) (golem.InvalidationStream, error) {
	return openInvalidations(ctx, caller, "WatchOwnAlerts")
}

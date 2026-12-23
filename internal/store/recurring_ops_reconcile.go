package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

type seriesWriter interface {
	seriesFinder
	Create(ctx context.Context, input RecurringSeriesCreateInput, projection ...golem.Projection[RecurringSeries]) (golem.Row[RecurringSeries], error)
	Update(ctx context.Context, target golem.MutationTarget[RecurringSeries], input RecurringSeriesUpdateInput, projection ...golem.Projection[RecurringSeries]) (golem.Row[RecurringSeries], error)
	UpdateMany(ctx context.Context, where golem.Predicate[RecurringSeries], input RecurringSeriesUpdateManyInput) (int64, error)
	Delete(ctx context.Context, target golem.MutationTarget[RecurringSeries], projection ...golem.Projection[RecurringSeries]) (golem.Row[RecurringSeries], error)
}

type recurringTx struct {
	series     seriesWriter
	events     eventFinder
	payeeRules payeeRuleReader
	alerts     alertWriter
}

func systemRecurringTx(tx *SystemTx[Principal]) recurringTx {
	return recurringTx{series: tx.RecurringSerieses, events: tx.Events, payeeRules: tx.PayeeRules, alerts: tx.Alerts}
}

func callerRecurringTx(tx *CallerTx[Principal]) recurringTx {
	return recurringTx{series: tx.RecurringSerieses, events: tx.Events, payeeRules: tx.PayeeRules, alerts: tx.Alerts}
}

// ReconcileRecurring recomputes userID's recurring series inside tx from the user's
// counted purchases: existing series follow payee merges, series are created, updated,
// ended or removed to match what the purchases show, and price increase alerts are raised
// or refreshed. It is called by the System after the ledger changes and returns any
// storage or calendar error.
func ReconcileRecurring(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	return refreshRecurring(ctx, systemRecurringTx(tx), userID)
}

func refreshRecurring(ctx context.Context, tx recurringTx, userID golem.UUID) error {
	today, err := applicationToday()
	if err != nil {
		return err
	}
	charges, err := loadPurchaseCharges(ctx, tx.events, Events.UserID.Eq(userID))
	if err != nil {
		return err
	}
	records, err := currentSeriesRecords(ctx, tx, userID)
	if err != nil {
		return err
	}
	if err := applyRecurringPlan(ctx, tx.series, userID, records, recurring.Reconcile(charges, knownOf(records), today)); err != nil {
		return err
	}
	return raisePriceAlerts(ctx, tx, userID, today)
}

func currentSeriesRecords(ctx context.Context, tx recurringTx, userID golem.UUID) ([]seriesRecord, error) {
	records, err := loadSeriesRecords(ctx, tx.series, RecurringSerieses.UserID.Eq(userID))
	if err != nil {
		return nil, err
	}
	return followPayeeMerges(ctx, tx, userID, records)
}

func followPayeeMerges(ctx context.Context, tx recurringTx, userID golem.UUID, records []seriesRecord) ([]seriesRecord, error) {
	rules, err := payeeRuleStates(ctx, tx.payeeRules, userID)
	if err != nil {
		return nil, err
	}
	resolver := payeeResolverOf(rules)
	for i, record := range records {
		resolved := resolver.Resolve(record.payeeKey)
		if resolved == record.payeeKey {
			continue
		}
		if _, err := tx.series.UpdateMany(ctx, RecurringSerieses.ID.Eq(record.id), RecurringSerieses.UpdateMany(RecurringSerieses.PayeeKey.Set(resolved))); err != nil {
			return nil, err
		}
		records[i].payeeKey = resolved
	}
	return records, nil
}

type seriesState struct {
	amount      golem.Decimal
	frequency   recurring.Frequency
	lastSeen    golem.Date
	occurrences int32
	priceChange golem.Null[recurring.PriceChange]
}

func (r seriesRecord) state() seriesState {
	return seriesState{amount: r.amount, frequency: r.frequency, lastSeen: r.lastSeen, occurrences: r.occurrences, priceChange: r.priceChange}
}

func stateOfSeries(series recurring.Series) seriesState {
	return seriesState{amount: series.Price, frequency: series.Frequency, lastSeen: series.LastSeen, occurrences: int32(series.Occurrences), priceChange: series.Change}
}

func (s seriesState) changes() []golem.UpdateManyValue[RecurringSeries] {
	previousAmount, priceChangedOn := RecurringSerieses.PreviousAmount.Null(), RecurringSerieses.PriceChangedOn.Null()
	if change := s.priceChange; change.Valid {
		previousAmount, priceChangedOn = RecurringSerieses.PreviousAmount.Set(change.Value.From), RecurringSerieses.PriceChangedOn.Set(change.Value.ChangedOn)
	}
	return []golem.UpdateManyValue[RecurringSeries]{
		RecurringSerieses.Amount.Set(s.amount),
		RecurringSerieses.Frequency.Set(RecurringFrequency(s.frequency)),
		RecurringSerieses.LastSeen.Set(s.lastSeen),
		RecurringSerieses.Occurrences.Set(s.occurrences),
		previousAmount,
		priceChangedOn,
	}
}

func seriesInput(userID golem.UUID, origin RecurringOrigin, series recurring.Series) RecurringSeriesCreateInput {
	state := stateOfSeries(series)
	previousAmount, priceChangedOn := RecurringSerieses.PreviousAmount.CreateNull(), RecurringSerieses.PriceChangedOn.CreateNull()
	if change := state.priceChange; change.Valid {
		previousAmount, priceChangedOn = RecurringSerieses.PreviousAmount.Create(change.Value.From), RecurringSerieses.PriceChangedOn.Create(change.Value.ChangedOn)
	}
	return RecurringSerieses.Create(
		RecurringSerieses.UserID.Create(userID),
		RecurringSerieses.PayeeKey.Create(series.PayeeKey),
		RecurringSerieses.Currency.Create(series.Currency),
		RecurringSerieses.Amount.Create(state.amount),
		RecurringSerieses.Frequency.Create(RecurringFrequency(state.frequency)),
		RecurringSerieses.Origin.Create(origin),
		RecurringSerieses.LastSeen.Create(state.lastSeen),
		RecurringSerieses.Occurrences.Create(state.occurrences),
		previousAmount,
		priceChangedOn,
		RecurringSerieses.Pricing.Create(RecurringPricing(series.Pricing)),
		RecurringSerieses.AnchorOn.Create(series.Anchor.On),
		RecurringSerieses.AnchorAmount.Create(series.Anchor.Amount),
	)
}

func applyRecurringPlan(ctx context.Context, series seriesWriter, userID golem.UUID, records []seriesRecord, plan recurring.Plan) error {
	stored := make(map[golem.UUID]seriesState, len(records))
	for _, record := range records {
		stored[record.id] = record.state()
	}
	for _, id := range plan.Deletes {
		if _, err := series.Delete(ctx, RecurringSerieses.ByID.Value(id), seriesIdentity()); err != nil {
			return err
		}
	}
	for _, update := range plan.Updates {
		next := stateOfSeries(update.Series)
		if stored[update.ID] == next {
			continue
		}
		changes := next.changes()
		if _, err := series.UpdateMany(ctx, RecurringSerieses.ID.Eq(update.ID), RecurringSerieses.UpdateMany(changes[0], changes[1:]...)); err != nil {
			return err
		}
	}
	for _, created := range plan.Creates {
		if _, err := series.Create(ctx, seriesInput(userID, RecurringDetected, created), seriesIdentity()); err != nil {
			return err
		}
	}
	return nil
}

package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

const (
	markRecurringOperation    = "markRecurring"
	dismissRecurringOperation = "dismissRecurring"
	restoreRecurringOperation = "restoreRecurring"
	recurringConflictRetries  = 3
)

var (
	refuseNotAPurchase = refusal{"NOT_A_PURCHASE", markRecurringOperation, "eventId", "only a purchase can be marked as recurring"}.err
	refuseNotBooked    = refusal{"NOT_BOOKED", markRecurringOperation, "eventId", "a pending payment cannot be marked as recurring until it is booked"}.err
)

// MarkRecurring marks the purchase args.EventID as a recurring payment of the calling
// user, with args.Frequency and optionally args.Pricing, and returns the recurring series it
// now belongs to. The marked series replaces or revives an overlapping series, and
// recurring series are then recomputed. An event that is not a counted purchase is refused
// with NOT_A_PURCHASE and one that is not booked with NOT_BOOKED. It needs a read_write
// credential. Rows written, in one transaction with conflict retries: series rows created,
// updated or deleted, including by the recompute, and price increase alerts raised or
// refreshed.
func MarkRecurring(ctx context.Context, caller *Caller[Principal], args MarkRecurringArgs) (golem.Row[RecurringSeries], error) {
	if err := requireWritable(ctx, markRecurringOperation); err != nil {
		return golem.Row[RecurringSeries]{}, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var marked golem.Row[RecurringSeries]
	_, err := runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		writes := callerRecurringTx(tx)
		if err := requireMarkablePurchase(ctx, tx, args.EventID); err != nil {
			return err
		}
		purchases, err := loadPurchases(ctx, tx.Events, Events.UserID.Eq(userID))
		if err != nil {
			return err
		}
		records, err := currentSeriesRecords(ctx, writes, userID)
		if err != nil {
			return err
		}
		payment := slices.IndexFunc(purchases, func(purchase purchaseCharge) bool { return purchase.eventID == args.EventID })
		if payment < 0 {
			return refuseNotBooked(nil)
		}
		pricing := golem.Null[recurring.Pricing]{}
		if chosen, set := args.Pricing.Get(); set {
			pricing = golem.Null[recurring.Pricing]{Valid: true, Value: recurring.Pricing(chosen)}
		}
		marking := recurring.Mark(chargesOfPurchases(purchases), knownOf(records), payment, recurring.Frequency(args.Frequency), pricing)
		id, err := saveMarking(ctx, writes.series, userID, marking)
		if err != nil {
			return err
		}
		if err := refreshRecurring(ctx, writes, userID); err != nil {
			return err
		}
		marked, err = tx.RecurringSerieses.FindUnique(ctx, RecurringSerieses.ByID.Value(id), seriesIdentity())
		return err
	}, golem.RetryConflicts(recurringConflictRetries))
	return marked, err
}

func saveMarking(ctx context.Context, series seriesWriter, userID golem.UUID, marking recurring.Marking) (golem.UUID, error) {
	for _, id := range marking.Deletes {
		if _, err := series.Delete(ctx, RecurringSerieses.ByID.Value(id), seriesIdentity()); err != nil {
			return golem.UUID{}, err
		}
	}
	if remarked := marking.Remarked; remarked.Valid {
		tracked := marking.Series.Tracked
		_, err := series.Update(ctx, RecurringSerieses.ByID.Value(remarked.Value), RecurringSerieses.Update(
			RecurringSerieses.AnchorOn.Set(tracked.Anchor.On),
			RecurringSerieses.AnchorAmount.Set(tracked.Anchor.Amount),
			RecurringSerieses.Frequency.Set(RecurringFrequency(tracked.Frequency)),
			RecurringSerieses.Pricing.Set(RecurringPricing(tracked.Pricing)),
			RecurringSerieses.Status.Set(RecurringActive),
		), seriesIdentity())
		return remarked.Value, err
	}
	created, err := series.Create(ctx, seriesInput(userID, RecurringUser, marking.Series), seriesIdentity())
	if err != nil {
		return golem.UUID{}, err
	}
	id, _ := golem.Value(created, RecurringSerieses.ID).Get()
	return id, nil
}

func requireMarkablePurchase(ctx context.Context, tx *CallerTx[Principal], eventID golem.UUID) error {
	row, err := tx.Events.FindUnique(ctx, Events.ByID.Value(eventID), markableEventColumns())
	if err != nil {
		return err
	}
	purchase, err := purchaseChargeOf(row)
	if err != nil {
		return err
	}
	return markingRefusal(row, purchase)
}

// DismissRecurring hides the recurring series args.SeriesID for the calling user and
// returns it. Recurring series are then recomputed; a series that the recomputation drops
// is refused with NO_LONGER_RECURRING. It needs a read_write credential. Rows written, in
// one transaction: the series status, series rows created, updated or deleted by the
// recompute, and price increase alerts raised or refreshed.
func DismissRecurring(ctx context.Context, caller *Caller[Principal], args DismissRecurringArgs) (golem.Row[RecurringSeries], error) {
	return setSeriesStatus(ctx, caller, dismissRecurringOperation, args.SeriesID, RecurringDismissed)
}

// RestoreRecurring sets the recurring series args.SeriesID of the calling user to active,
// whatever its current status, and returns it. Recurring series are then recomputed; a
// series that the recomputation drops is refused with NO_LONGER_RECURRING. It needs a
// read_write credential. Rows written, in one transaction: the series status, series rows
// created, updated or deleted by the recompute, and price increase alerts raised or
// refreshed.
func RestoreRecurring(ctx context.Context, caller *Caller[Principal], args RestoreRecurringArgs) (golem.Row[RecurringSeries], error) {
	return setSeriesStatus(ctx, caller, restoreRecurringOperation, args.SeriesID, RecurringActive)
}

func setSeriesStatus(ctx context.Context, caller *Caller[Principal], operation string, seriesID golem.UUID, status RecurringStatus) (golem.Row[RecurringSeries], error) {
	if err := requireWritable(ctx, operation); err != nil {
		return golem.Row[RecurringSeries]{}, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var changed golem.Row[RecurringSeries]
	_, err := runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		if _, err := tx.RecurringSerieses.Update(ctx, RecurringSerieses.ByID.Value(seriesID), RecurringSerieses.Update(RecurringSerieses.Status.Set(status)), seriesIdentity()); err != nil {
			return err
		}
		if err := refreshRecurring(ctx, callerRecurringTx(tx), userID); err != nil {
			return err
		}
		kept, found, err := tx.RecurringSerieses.FindFirst(ctx, RecurringSerieses.Where(RecurringSerieses.ID.Eq(seriesID)), seriesIdentity())
		if err != nil {
			return err
		}
		if !found {
			return refusal{"NO_LONGER_RECURRING", operation, "seriesId", "this series is no longer recurring, so it stays hidden"}.err(nil)
		}
		changed = kept
		return nil
	}, golem.RetryConflicts(recurringConflictRetries))
	return changed, err
}

// NextExpected is the field resolver for the date a recurring series is next expected: its
// last seen date advanced by its frequency. It returns errIncompleteSeriesRow when the
// row lacks either column.
func (RecurringSeries) NextExpected(_ context.Context, row golem.Row[RecurringSeries], _ RecurringSeriesFieldArgs) (golem.Date, error) {
	return nextExpectedOf(row)
}

func nextExpectedOf(row golem.Row[RecurringSeries]) (golem.Date, error) {
	lastSeen, hasLastSeen := golem.Value(row, RecurringSerieses.LastSeen).Get()
	frequency, hasFrequency := golem.Value(row, RecurringSerieses.Frequency).Get()
	if !hasLastSeen || !hasFrequency {
		return golem.Date{}, errIncompleteSeriesRow
	}
	return recurring.NextExpected(lastSeen, recurring.Frequency(frequency))
}

// Standing is the field resolver for where a recurring series stands today in the viewer's
// time zone, derived from its last seen date and frequency. It returns
// errIncompleteSeriesRow when the row lacks either column.
func (RecurringSeries) Standing(ctx context.Context, row golem.Row[RecurringSeries], _ RecurringSeriesFieldArgs) (RecurringStanding, error) {
	schedule, err := seriesScheduleOf(ctx, row)
	if err != nil {
		return "", err
	}
	return RecurringStanding(recurring.StandingOf(schedule.lastSeen, schedule.frequency, schedule.today)), nil
}

// Timing is the field resolver for how a recurring series' next payment relates to today in
// the viewer's time zone, derived from its last seen date and frequency. It returns
// errIncompleteSeriesRow when the row lacks either column.
func (RecurringSeries) Timing(ctx context.Context, row golem.Row[RecurringSeries], _ RecurringSeriesFieldArgs) (RecurringTiming, error) {
	schedule, err := seriesScheduleOf(ctx, row)
	if err != nil {
		return "", err
	}
	timing, err := recurring.TimingOf(schedule.lastSeen, schedule.frequency, schedule.today)
	return RecurringTiming(timing), err
}

// PriceChangeRecent is the field resolver that tells whether the series' price changed
// recently, judged against today in the viewer's time zone. It is false when the series
// has no price change.
func (RecurringSeries) PriceChangeRecent(ctx context.Context, row golem.Row[RecurringSeries], _ RecurringSeriesFieldArgs) (bool, error) {
	changedOn, changed := golem.Value(row, RecurringSerieses.PriceChangedOn).Get()
	if !changed {
		return false, nil
	}
	today, err := viewerToday(ctx)
	if err != nil {
		return false, err
	}
	return recurring.PriceChangeRecent(changedOn, today), nil
}

type seriesSchedule struct {
	lastSeen  golem.Date
	frequency recurring.Frequency
	today     golem.Date
}

func seriesScheduleOf(ctx context.Context, row golem.Row[RecurringSeries]) (seriesSchedule, error) {
	lastSeen, hasLastSeen := golem.Value(row, RecurringSerieses.LastSeen).Get()
	frequency, hasFrequency := golem.Value(row, RecurringSerieses.Frequency).Get()
	if !hasLastSeen || !hasFrequency {
		return seriesSchedule{}, errIncompleteSeriesRow
	}
	today, err := viewerToday(ctx)
	if err != nil {
		return seriesSchedule{}, err
	}
	return seriesSchedule{lastSeen: lastSeen, frequency: recurring.Frequency(frequency), today: today}, nil
}

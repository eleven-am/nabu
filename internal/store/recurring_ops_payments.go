package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

// RecurringPayments pages through the payments held by the recurring series
// request's SeriesID, as the transaction feed's events in feed order, using keyset paging.
// An unknown series, or one of another user, yields an empty page. It only reads, through
// the Principal caller.
func RecurringPayments(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[RecurringPaymentsArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	var failed golem.PageBatch[golem.Row[Event]]
	eventIDs, err := paymentsHeldBySeries(ctx, caller, request.Arguments().SeriesID)
	if err != nil || len(eventIDs) == 0 {
		return failed, err
	}
	rows, next, err := TransactionFeedPage(ctx, caller, Events.ID.In(eventIDs...), request.State(), int(request.Take()))
	if err != nil {
		return failed, err
	}
	return golem.PageItems(rows, uint32(len(rows)), next), nil
}

func paymentsHeldBySeries(ctx context.Context, caller *Caller[Principal], seriesID golem.UUID) ([]golem.UUID, error) {
	rows, err := caller.RecurringSerieses.FindMany(ctx,
		RecurringSerieses.Where(RecurringSerieses.ID.Eq(seriesID)),
		RecurringSerieses.Take(1),
		seriesRecordFields(),
	)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	series, err := seriesRecordOf(rows[0])
	if err != nil {
		return nil, err
	}
	payments, err := seriesPayments(ctx, caller.Events, caller.RecurringSerieses, paymentsOfSeries{
		userID: golem.ActorFrom[Actor](ctx).UserID, seriesID: series.id, payeeKey: series.payeeKey, currency: series.currency,
	})
	if err != nil {
		return nil, err
	}
	eventIDs := make([]golem.UUID, len(payments))
	for i, payment := range payments {
		eventIDs[i] = payment.eventID
	}
	return eventIDs, nil
}

type paymentsOfSeries struct {
	userID   golem.UUID
	seriesID golem.UUID
	payeeKey string
	currency string
}

func seriesPayments(ctx context.Context, events eventFinder, serieses seriesFinder, of paymentsOfSeries) ([]purchaseCharge, error) {
	purchases, err := loadPurchases(ctx, events, Events.UserID.Eq(of.userID).And(Events.PayeeKey.Eq(of.payeeKey)).And(Events.Currency.Eq(of.currency)))
	if err != nil {
		return nil, err
	}
	siblings, err := loadSeriesRecords(ctx, serieses, RecurringSerieses.UserID.Eq(of.userID).And(RecurringSerieses.PayeeKey.Eq(of.payeeKey)).And(RecurringSerieses.Currency.Eq(of.currency)))
	if err != nil {
		return nil, err
	}
	held := heldPayments(siblings, purchases)[of.seriesID]
	return slices.DeleteFunc(purchases, func(purchase purchaseCharge) bool {
		return !slices.Contains(held, purchase.eventID)
	}), nil
}

func heldPayments(records []seriesRecord, purchases []purchaseCharge) map[golem.UUID][]golem.UUID {
	holdings := recurring.Holdings(chargesOfPurchases(purchases), knownOf(records))
	held := make(map[golem.UUID][]golem.UUID, len(holdings))
	for id, members := range holdings {
		for _, member := range members {
			held[id] = append(held[id], purchases[member].eventID)
		}
	}
	return held
}

// WatchSeriesOfPayments is the live-query scope for the series behind RecurringPayments:
// the actor's series args.SeriesID. It never fails.
func WatchSeriesOfPayments(_ context.Context, actor Actor, args RecurringPaymentsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID).And(RecurringSerieses.ID.Eq(args.SeriesID)), nil
}

// WatchPaymentsOfSeries is the live-query scope for the events behind RecurringPayments:
// all of the actor's events. It never fails.
func WatchPaymentsOfSeries(_ context.Context, actor Actor, _ RecurringPaymentsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchAccountsOfPayments is the live-query scope for the accounts behind
// RecurringPayments: all of the actor's accounts. It never fails.
func WatchAccountsOfPayments(_ context.Context, actor Actor, _ RecurringPaymentsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchBankSessionsOfPayments is the live-query scope for the bank sessions behind
// RecurringPayments: all of the actor's bank sessions. It never fails.
func WatchBankSessionsOfPayments(_ context.Context, actor Actor, _ RecurringPaymentsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// RecurringSeriesOfEvent returns the recurring series of the calling user that holds the
// event args.EventID as one of its payments, or nil when the event is not a booked
// purchase or no series holds it. When several series hold it, an active series marked by
// the user wins over another active series, which wins over an inactive one. It only
// reads, through the Principal caller.
func RecurringSeriesOfEvent(ctx context.Context, caller *Caller[Principal], args RecurringSeriesOfEventArgs) (*golem.Row[RecurringSeries], error) {
	holding, err := SeriesHoldingEvents(ctx, caller, []golem.UUID{args.EventID})
	if err != nil {
		return nil, err
	}
	owner, found := holding[args.EventID]
	if !found {
		return nil, nil
	}
	row, err := caller.RecurringSerieses.FindUnique(ctx, RecurringSerieses.ByID.Value(owner), recurringSeriesView())
	if err != nil {
		return nil, err
	}
	return &row, nil
}

type chargedPayee struct {
	userID   golem.UUID
	payeeKey string
	currency string
}

// SeriesHoldingEvents maps each booked purchase among eventIDs to the ID of the recurring
// series that holds it, under the ranking described for RecurringSeriesOfEvent. Events held
// by no series are absent from the result. It only reads, through the Principal caller.
func SeriesHoldingEvents(ctx context.Context, caller *Caller[Principal], eventIDs []golem.UUID) (map[golem.UUID]golem.UUID, error) {
	return seriesHoldingEvents(ctx, caller.Events, caller.RecurringSerieses, eventIDs)
}

func seriesHoldingEvents(ctx context.Context, events eventFinder, series seriesFinder, eventIDs []golem.UUID) (map[golem.UUID]golem.UUID, error) {
	holding := make(map[golem.UUID]golem.UUID, len(eventIDs))
	if len(eventIDs) == 0 {
		return holding, nil
	}
	rows, err := events.FindMany(ctx, Events.Where(Events.ID.In(eventIDs...).And(bookedPurchases())), Events.Select(Events.ID, Events.UserID, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount))
	if err != nil {
		return nil, err
	}
	paymentsOfPayee := map[chargedPayee][]golem.UUID{}
	for _, row := range rows {
		payment, err := purchaseChargeOf(row)
		if err != nil {
			return nil, err
		}
		user, err := selectedValue(row, Events.UserID)
		if err != nil {
			return nil, err
		}
		payee := chargedPayee{userID: user, payeeKey: payment.charge.PayeeKey, currency: payment.charge.Currency}
		paymentsOfPayee[payee] = append(paymentsOfPayee[payee], payment.eventID)
	}
	for payee, payments := range paymentsOfPayee {
		purchases, err := loadPurchases(ctx, events, Events.UserID.Eq(payee.userID).And(Events.PayeeKey.Eq(payee.payeeKey), Events.Currency.Eq(payee.currency)))
		if err != nil {
			return nil, err
		}
		records, err := loadSeriesRecords(ctx, series, RecurringSerieses.UserID.Eq(payee.userID).And(RecurringSerieses.PayeeKey.Eq(payee.payeeKey), RecurringSerieses.Currency.Eq(payee.currency)))
		if err != nil {
			return nil, err
		}
		for _, eventID := range payments {
			if owner, held := seriesHoldingPayment(records, purchases, eventID); held {
				holding[eventID] = owner
			}
		}
	}
	return holding, nil
}

func seriesHoldingPayment(records []seriesRecord, purchases []purchaseCharge, eventID golem.UUID) (golem.UUID, bool) {
	held := heldPayments(records, purchases)
	holding := slices.DeleteFunc(slices.Clone(records), func(record seriesRecord) bool {
		return !slices.Contains(held[record.id], eventID)
	})
	if len(holding) == 0 {
		return golem.UUID{}, false
	}
	slices.SortStableFunc(holding, func(a, b seriesRecord) int { return a.holdingRank() - b.holdingRank() })
	return holding[0].id, true
}

func (r seriesRecord) holdingRank() int {
	switch {
	case r.status == RecurringActive && r.origin == RecurringUser:
		return 0
	case r.status == RecurringActive:
		return 1
	default:
		return 2
	}
}

// WatchSeriesOfEvent is the live-query scope for RecurringSeriesOfEvent's series: all of
// the actor's series. It never fails.
func WatchSeriesOfEvent(_ context.Context, actor Actor, _ RecurringSeriesOfEventArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchPaymentsOfEvent is the live-query scope for RecurringSeriesOfEvent's payments: all of
// the actor's events. It never fails.
func WatchPaymentsOfEvent(_ context.Context, actor Actor, _ RecurringSeriesOfEventArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

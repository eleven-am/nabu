package store

import (
	"context"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

// RecurringOffer tells what the user may do with a payment about recurring series. CanMark
// says the payment can be marked as recurring. TrackSeparately, when set, is the frequency
// of the series the payee already has, so the payment can be offered as a separate series
// beside it.
type RecurringOffer struct {
	// CanMark reports whether the transaction can anchor a recurring charge.
	CanMark bool `golem:"graphql=canMark"`
	// TrackSeparately gives the frequency to offer when following this payment as a separate series.
	TrackSeparately *RecurringFrequency `golem:"graphql=trackSeparately"`
}

// EventFieldArgs is the argument type of per-event field loaders that take no arguments.
type EventFieldArgs struct{}

func markableEventColumns() golem.Projection[Event] {
	return Events.Select(Events.ID, Events.UserID, Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount)
}

func markingRefusal(row golem.Row[Event], purchase purchaseCharge) error {
	if kind, _ := golem.Value(row, Events.Kind).Get(); kind != EventPurchase || !purchase.charge.Counts() {
		return refuseNotAPurchase(nil)
	}
	if status, _ := golem.Value(row, Events.Status).Get(); status != RecordBooked {
		return refuseNotBooked(nil)
	}
	return nil
}

func offerFor(eventID golem.UUID, purchases []purchaseCharge, records []seriesRecord, today golem.Date) RecurringOffer {
	if _, held := seriesHoldingPayment(records, purchases, eventID); held {
		return RecurringOffer{}
	}
	offer := RecurringOffer{CanMark: true}
	if beside, found := latestShownSeries(records, today); found {
		frequency := RecurringFrequency(beside.frequency)
		offer.TrackSeparately = &frequency
	}
	return offer
}

func latestShownSeries(records []seriesRecord, today golem.Date) (seriesRecord, bool) {
	shown := slices.DeleteFunc(slices.Clone(records), func(record seriesRecord) bool {
		return record.status != RecurringActive || recurring.StandingOf(record.lastSeen, record.frequency, today) == recurring.Ended
	})
	if len(shown) == 0 {
		return seriesRecord{}, false
	}
	slices.SortStableFunc(shown, func(a, b seriesRecord) int {
		if byDay := strings.Compare(b.lastSeen.String(), a.lastSeen.String()); byDay != 0 {
			return byDay
		}
		return strings.Compare(a.id.String(), b.id.String())
	})
	return shown[0], true
}

type offerPayee struct {
	userID   golem.UUID
	payeeKey string
	currency string
}

// LoadEventRecurringOffers is the batch loader for an event's recurring offer: for each
// event ID it returns whether the event can be marked as recurring and whether it may be
// tracked beside an existing series. Events that are not booked counted purchases, and
// events already held by a series, get the empty offer. Every requested ID has an entry.
// It reads as the System and returns ErrSystemNotBound when none is bound. The args are
// unused.
func LoadEventRecurringOffers(ctx context.Context, eventIDs []golem.UUID, _ EventFieldArgs) (map[golem.UUID]RecurringOffer, error) {
	offers := make(map[golem.UUID]RecurringOffer, len(eventIDs))
	for _, id := range eventIDs {
		offers[id] = RecurringOffer{}
	}
	if len(eventIDs) == 0 {
		return offers, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	today, err := viewerToday(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := system.Events.FindMany(ctx, Events.Where(Events.ID.In(eventIDs...)), markableEventColumns())
	if err != nil {
		return nil, err
	}
	byPayee := map[offerPayee][]golem.UUID{}
	for _, row := range rows {
		purchase, err := purchaseChargeOf(row)
		if err != nil {
			return nil, err
		}
		if markingRefusal(row, purchase) != nil {
			continue
		}
		userID, ok := golem.Value(row, Events.UserID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		payee := offerPayee{userID: userID, payeeKey: purchase.charge.PayeeKey, currency: purchase.charge.Currency}
		byPayee[payee] = append(byPayee[payee], purchase.eventID)
	}
	for payee, events := range byPayee {
		purchases, err := loadPurchases(ctx, system.Events, Events.UserID.Eq(payee.userID).And(Events.PayeeKey.Eq(payee.payeeKey)).And(Events.Currency.Eq(payee.currency)))
		if err != nil {
			return nil, err
		}
		records, err := loadSeriesRecords(ctx, system.RecurringSerieses, RecurringSerieses.UserID.Eq(payee.userID).And(RecurringSerieses.PayeeKey.Eq(payee.payeeKey)).And(RecurringSerieses.Currency.Eq(payee.currency)))
		if err != nil {
			return nil, err
		}
		for _, eventID := range events {
			offers[eventID] = offerFor(eventID, purchases, records, today)
		}
	}
	return offers, nil
}

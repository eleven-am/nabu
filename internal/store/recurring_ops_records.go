package store

import (
	"context"
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

const recurringPageSize = 500

// errIncompleteSeriesRow is returned when a recurring series row lacks a selected field.
var errIncompleteSeriesRow = errors.New("recurring series row is missing a selected field")

// seriesRecord is a stored recurring series in the form the recurring package works with.
type seriesRecord struct {
	id          golem.UUID
	payeeKey    string
	currency    string
	amount      golem.Decimal
	frequency   recurring.Frequency
	pricing     recurring.Pricing
	anchor      recurring.Anchor
	status      RecurringStatus
	origin      RecurringOrigin
	lastSeen    golem.Date
	occurrences int32
	priceChange golem.Null[recurring.PriceChange]
	createdAt   time.Time
}

// seriesRecordOf reads a series row selected with seriesRecordFields. The price change is set only
// when both the previous amount and the change date are stored. It fails with errIncompleteSeriesRow
// on a missing column.
func seriesRecordOf(row golem.Row[RecurringSeries]) (seriesRecord, error) {
	fields := rowFields[RecurringSeries]{row: row}
	record := seriesRecord{
		id:          required(&fields, RecurringSerieses.ID),
		payeeKey:    required(&fields, RecurringSerieses.PayeeKey),
		currency:    required(&fields, RecurringSerieses.Currency),
		amount:      required(&fields, RecurringSerieses.Amount),
		frequency:   recurring.Frequency(required(&fields, RecurringSerieses.Frequency)),
		pricing:     recurring.Pricing(required(&fields, RecurringSerieses.Pricing)),
		anchor:      recurring.Anchor{On: required(&fields, RecurringSerieses.AnchorOn), Amount: required(&fields, RecurringSerieses.AnchorAmount)},
		status:      required(&fields, RecurringSerieses.Status),
		origin:      required(&fields, RecurringSerieses.Origin),
		lastSeen:    required(&fields, RecurringSerieses.LastSeen),
		occurrences: required(&fields, RecurringSerieses.Occurrences),
		createdAt:   required(&fields, RecurringSerieses.CreatedAt),
	}
	previous := optional(&fields, RecurringSerieses.PreviousAmount)
	changedOn := optional(&fields, RecurringSerieses.PriceChangedOn)
	if fields.err != nil {
		return seriesRecord{}, errIncompleteSeriesRow
	}
	if previous.Valid && changedOn.Valid {
		record.priceChange = golem.Null[recurring.PriceChange]{Valid: true, Value: recurring.PriceChange{From: previous.Value, To: record.amount, ChangedOn: changedOn.Value}}
	}
	return record, nil
}

// seriesRecordFields selects the columns seriesRecordOf reads.
func seriesRecordFields() golem.Projection[RecurringSeries] {
	return RecurringSerieses.Select(
		RecurringSerieses.ID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency,
		RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences,
		RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn, RecurringSerieses.Pricing, RecurringSerieses.AnchorOn,
		RecurringSerieses.AnchorAmount, RecurringSerieses.CreatedAt,
	)
}

// tracked returns the fields that identify what the series tracks.
func (r seriesRecord) tracked() recurring.Tracked {
	return recurring.Tracked{PayeeKey: r.payeeKey, Currency: r.currency, Frequency: r.frequency, Pricing: r.pricing, Anchor: r.anchor}
}

// known returns the series as the recurring package knows it. It is marked when the user created it
// and dismissed when its status is dismissed.
func (r seriesRecord) known() recurring.Known {
	return recurring.Known{
		ID:        r.id,
		Tracked:   r.tracked(),
		Price:     r.amount,
		Marked:    r.origin == RecurringUser,
		Dismissed: r.status == RecurringDismissed,
		CreatedAt: r.createdAt,
	}
}

// knownOf converts every record with known.
func knownOf(records []seriesRecord) []recurring.Known {
	known := make([]recurring.Known, len(records))
	for i, record := range records {
		known[i] = record.known()
	}
	return known
}

// seriesIdentity selects only the series ID.
func seriesIdentity() golem.Projection[RecurringSeries] {
	return RecurringSerieses.Select(RecurringSerieses.ID)
}

// seriesFinder is the read access to recurring series, satisfied by a transaction or a table.
type seriesFinder interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[RecurringSeries]) ([]golem.Row[RecurringSeries], error)
}

// loadSeriesRecords reads every series matching scope, in pages ordered by ID.
func loadSeriesRecords(ctx context.Context, finder seriesFinder, scope golem.Predicate[RecurringSeries]) ([]seriesRecord, error) {
	return readAllPages(
		recurringPageSize,
		func(after []golem.ReadOption[RecurringSeries]) ([]seriesRecord, error) {
			page, err := finder.FindMany(ctx, append([]golem.ReadOption[RecurringSeries]{
				RecurringSerieses.Where(scope),
				RecurringSerieses.OrderBy(RecurringSerieses.ID.Asc()),
				RecurringSerieses.Take(recurringPageSize),
				seriesRecordFields(),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			records := make([]seriesRecord, len(page))
			for i, row := range page {
				if records[i], err = seriesRecordOf(row); err != nil {
					return nil, err
				}
			}
			return records, nil
		},
		func(record seriesRecord) (golem.UUID, error) {
			return record.id, nil
		},
		RecurringSerieses.ByID.Value,
	)
}

// eventFinder is the read access to events, satisfied by a transaction or a table.
type eventFinder interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[Event]) ([]golem.Row[Event], error)
}

// bookedPurchases matches purchase events that are booked.
func bookedPurchases() golem.Predicate[Event] {
	return Events.Kind.Eq(EventPurchase).And(Events.Status.Eq(RecordBooked))
}

// loadPurchaseCharges reads the booked purchases matching scope as recurring charges.
func loadPurchaseCharges(ctx context.Context, finder eventFinder, scope golem.Predicate[Event]) ([]recurring.Charge, error) {
	purchases, err := loadPurchases(ctx, finder, scope)
	if err != nil {
		return nil, err
	}
	return chargesOfPurchases(purchases), nil
}

// chargesOfPurchases returns the charge of each purchase, in order.
func chargesOfPurchases(purchases []purchaseCharge) []recurring.Charge {
	charges := make([]recurring.Charge, len(purchases))
	for i, purchase := range purchases {
		charges[i] = purchase.charge
	}
	return charges
}

// loadPurchases reads every booked purchase event matching scope, in pages ordered by ID, with its
// event ID and charge.
func loadPurchases(ctx context.Context, finder eventFinder, scope golem.Predicate[Event]) ([]purchaseCharge, error) {
	return readAllPages(
		recurringPageSize,
		func(after []golem.ReadOption[Event]) ([]purchaseCharge, error) {
			page, err := finder.FindMany(ctx, append([]golem.ReadOption[Event]{
				Events.Where(scope.And(bookedPurchases())),
				Events.OrderBy(Events.ID.Asc()),
				Events.Take(recurringPageSize),
				Events.Select(Events.ID, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			charges := make([]purchaseCharge, len(page))
			for i, row := range page {
				if charges[i], err = purchaseChargeOf(row); err != nil {
					return nil, err
				}
			}
			return charges, nil
		},
		func(charge purchaseCharge) (golem.UUID, error) {
			return charge.eventID, nil
		},
		Events.ByID.Value,
	)
}

// purchaseCharge is a booked purchase event with the charge the recurring package sees: payee key,
// normalised currency, booking date and amount.
type purchaseCharge struct {
	eventID golem.UUID
	charge  recurring.Charge
}

// purchaseChargeOf reads an event row selected with its ID, payee key, currency, date and amount,
// failing on a missing column.
func purchaseChargeOf(row golem.Row[Event]) (purchaseCharge, error) {
	fields := rowFields[Event]{row: row}
	charge := purchaseCharge{
		eventID: required(&fields, Events.ID),
		charge: recurring.Charge{
			PayeeKey: required(&fields, Events.PayeeKey),
			Currency: recurring.NormalizeCurrency(required(&fields, Events.Currency)),
			BookedOn: required(&fields, Events.Date),
			Amount:   required(&fields, Events.Amount),
		},
	}
	return charge, fields.err
}

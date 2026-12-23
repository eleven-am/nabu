package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// LoadRecurringSeriesNames is the batch loader for a recurring series' display name: for
// each series ID it returns the identified payee name; for a payee that is not identified
// yet, the bank's name on the series' last payment, falling back to the payee key. Every
// requested ID has an entry. It reads as the System and returns ErrSystemNotBound when none
// is bound. The args are unused.
func LoadRecurringSeriesNames(ctx context.Context, seriesIDs []golem.UUID, _ RecurringSeriesFieldArgs) (map[golem.UUID]string, error) {
	names := make(map[golem.UUID]string, len(seriesIDs))
	for _, seriesID := range seriesIDs {
		names[seriesID] = ""
	}
	if len(seriesIDs) == 0 {
		return names, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	merchants, err := seriesMerchants(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	owners := make(map[golem.UUID]payeeOwner, len(merchants))
	for seriesID, merchant := range merchants {
		owners[seriesID] = merchant.owner()
	}
	profiles, err := ownerProfiles(ctx, system, owners)
	if err != nil {
		return nil, err
	}
	unidentified := make(map[golem.UUID]seriesMerchant)
	for seriesID, merchant := range merchants {
		if name := profiles[merchant.owner()].name; name != "" {
			names[seriesID] = name
		} else {
			unidentified[seriesID] = merchant
		}
	}
	bankNames, err := lastPaymentNames(ctx, system, unidentified)
	if err != nil {
		return nil, err
	}
	for seriesID, merchant := range unidentified {
		names[seriesID] = merchant.payeeKey
		if name := bankNames[seriesID]; name != "" {
			names[seriesID] = name
		}
	}
	return names, nil
}

func lastPaymentNames(ctx context.Context, system System[Principal], merchants map[golem.UUID]seriesMerchant) (map[golem.UUID]string, error) {
	payments, err := lastPayments(ctx, system, merchants)
	if err != nil {
		return nil, err
	}
	eventIDs := make([]golem.UUID, 0, len(payments))
	for _, payment := range payments {
		eventIDs = append(eventIDs, payment.eventID)
	}
	eventNames, err := LoadEventPayeeNames(ctx, eventIDs, PayeeFieldArgs{})
	if err != nil {
		return nil, err
	}
	names := make(map[golem.UUID]string, len(merchants))
	for seriesID, merchant := range merchants {
		if payment, paid := payments[merchant]; paid {
			names[seriesID] = eventNames[payment.eventID]
		}
	}
	return names, nil
}

type lastPayment struct {
	eventID   golem.UUID
	payeeKey  string
	category  golem.Null[golem.UUID]
	accountID golem.UUID
}

func lastPayments(ctx context.Context, system System[Principal], merchants map[golem.UUID]seriesMerchant) (map[seriesMerchant]lastPayment, error) {
	payments := make(map[seriesMerchant]lastPayment, len(merchants))
	if len(merchants) == 0 {
		return payments, nil
	}
	userIDs := make([]golem.UUID, 0, len(merchants))
	currencies := make([]string, 0, len(merchants))
	lastSeenDates := make([]golem.Date, 0, len(merchants))
	for _, merchant := range merchants {
		userIDs = append(userIDs, merchant.userID)
		currencies = append(currencies, merchant.currency)
		lastSeenDates = append(lastSeenDates, merchant.lastSeen)
	}
	rows, err := system.Events.FindMany(ctx,
		Events.Where(golem.And(
			Events.UserID.In(userIDs...),
			Events.Currency.In(currencies...),
			Events.Date.In(lastSeenDates...),
			Events.Kind.Eq(EventPurchase),
		)),
		Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		Events.Select(Events.ID, Events.UserID, Events.PayeeKey, Events.Currency, Events.Date, Events.CategoryID, Events.AccountID),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		paid, payment, err := paymentOf(row)
		if err != nil {
			return nil, err
		}
		for _, merchant := range merchants {
			if _, known := payments[merchant]; !known && merchant.paidBy(paid, payment) {
				payments[merchant] = payment
			}
		}
	}
	return payments, nil
}

func (m seriesMerchant) paidBy(paid seriesMerchant, payment lastPayment) bool {
	return m.userID == paid.userID && m.currency == paid.currency && m.lastSeen == paid.lastSeen && m.payeeKey == payment.payeeKey
}

func paymentOf(row golem.Row[Event]) (seriesMerchant, lastPayment, error) {
	fields := rowFields[Event]{row: row}
	paid := seriesMerchant{
		userID:   required(&fields, Events.UserID),
		payeeKey: required(&fields, Events.PayeeKey),
		currency: required(&fields, Events.Currency),
		lastSeen: required(&fields, Events.Date),
	}
	payment := lastPayment{
		eventID:   required(&fields, Events.ID),
		payeeKey:  paid.payeeKey,
		category:  optional(&fields, Events.CategoryID),
		accountID: required(&fields, Events.AccountID),
	}
	return paid, payment, fields.err
}

package recurring

import (
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// Marking is the outcome of the user marking a payment as recurring: the series
// to store, the existing marked row it takes over (if any), and the rows to delete.
type Marking struct {
	Series   Series
	Remarked golem.Null[golem.UUID]
	Deletes  []golem.UUID
}

// Mark computes the effect of the user marking charges[payment] as recurring at
// the given frequency. A null pricing is inferred (see InferPricing). The new
// series is followed from that payment. Among the rows of the same payee and
// currency, oldest first, the first marked row that holds the payment is
// re-marked (taken over by the new series); detected rows holding the payment, and
// dismissed rows that suppress the new series, are deleted.
func Mark(charges []Charge, known []Known, payment int, frequency Frequency, pricing golem.Null[Pricing]) Marking {
	paid := charges[payment]
	tracked := Tracked{PayeeKey: paid.PayeeKey, Currency: NormalizeCurrency(paid.Currency), Frequency: frequency, Pricing: pricing.Value, Anchor: Anchor{On: paid.BookedOn, Amount: paid.Amount}}
	if !pricing.Valid {
		tracked.Pricing = InferPricing(charges, tracked.PayeeKey, tracked.Currency, frequency, tracked.Anchor)
	}
	marking := Marking{Series: Follow(charges, tracked)}
	holdings := Holdings(charges, known)
	for _, row := range oldestFirst(known) {
		if row.payee() != tracked.payee() {
			continue
		}
		holdsPayment := slices.Contains(holdings[row.ID], payment)
		switch {
		case row.Marked && !marking.Remarked.Valid && holdsPayment:
			marking.Remarked = golem.Null[golem.UUID]{Valid: true, Value: row.ID}
		case row.detected() && holdsPayment:
			marking.Deletes = append(marking.Deletes, row.ID)
		case row.Suppresses(marking.Series, charges):
			marking.Deletes = append(marking.Deletes, row.ID)
		}
	}
	return marking
}

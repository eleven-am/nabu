package recurring

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// Known is a stored series row. Marked means the user marked it as recurring;
// Dismissed means the user rejected it; a row that is neither was found by
// detection and is owned by it. Price is the last confirmed price.
type Known struct {
	ID golem.UUID
	Tracked
	Price     golem.Decimal
	Marked    bool
	Dismissed bool
	CreatedAt time.Time
}

// Suppresses reports whether this row stops the series from being shown: it must
// be dismissed, and the series must either contain the row's anchor payment or
// have a price within 10 percent of the row's price for the same payee and currency.
func (k Known) Suppresses(series Series, charges []Charge) bool {
	return k.Dismissed && (k.anchors(series, charges) || k.nearPriceOf(series))
}

// anchors reports whether the series is for the same payee and currency and contains this row's anchor payment.
func (k Known) anchors(series Series, charges []Charge) bool {
	return k.payee() == series.payee() && series.holds(charges, k.Anchor)
}

// nearPriceOf reports whether the series is for the same payee and currency at a price within 10 percent of this row's.
func (k Known) nearPriceOf(series Series) bool {
	return k.payee() == series.payee() && SameAmountBand(k.Price, series.Price)
}

// detected reports whether detection owns this row: neither marked nor dismissed.
func (k Known) detected() bool {
	return !k.Marked && !k.Dismissed
}

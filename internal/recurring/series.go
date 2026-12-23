package recurring

import (
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

// Frequency is how often a series is paid.
type Frequency string

const (
	// Monthly series repeat every month.
	Monthly Frequency = "monthly"
	// Quarterly series repeat every three months.
	Quarterly Frequency = "quarterly"
	// Yearly series repeat every twelve months.
	Yearly Frequency = "yearly"
)

// Pricing says whether a series is paid the same amount each time.
type Pricing string

const (
	// Fixed series are paid the same amount each time, allowing only recognised price changes.
	Fixed Pricing = "fixed"
	// Varying series follow the schedule whatever the amount.
	Varying Pricing = "varying"
)

// Charge is one booked payment. Currency is normalized when grouped.
type Charge struct {
	PayeeKey string
	Currency string
	BookedOn golem.Date
	Amount   golem.Decimal
}

// Counts reports whether the charge can be part of a series: it has a payee key and a non-zero amount.
func (c Charge) Counts() bool {
	return c.PayeeKey != "" && !isZero(c.Amount)
}

// PriceChange records the most recent change of price within a series and the day of the first payment at the new price.
type PriceChange struct {
	From      golem.Decimal
	To        golem.Decimal
	ChangedOn golem.Date
}

// Increased reports whether the new price is higher than the old one.
func (c PriceChange) Increased() bool {
	return compareAmounts(c.To, c.From) > 0
}

// Anchor identifies a series by one of its payments: the booking date and exact amount.
type Anchor struct {
	On     golem.Date
	Amount golem.Decimal
}

// is reports whether the charge was booked on the anchor's day for exactly the anchor's amount.
func (a Anchor) is(charge Charge) bool {
	return dayNumber(a.On) == dayNumber(charge.BookedOn) && compareAmounts(a.Amount, charge.Amount) == 0
}

// Tracked is the identity of a series: payee, currency, frequency, pricing and
// the anchor payment its chain is walked from.
type Tracked struct {
	PayeeKey  string
	Currency  string
	Frequency Frequency
	Pricing   Pricing
	Anchor    Anchor
}

// payee returns the payee and normalized currency of the tracked series.
func (t Tracked) payee() payeeCurrency {
	return payeeCurrency{payeeKey: t.PayeeKey, currency: NormalizeCurrency(t.Currency)}
}

// Series is a recurring payment found in the charges. Price is the current
// amount, LastSeen the date of its newest payment, Occurrences the number of
// payments, Members their positions in the charges slice, and Change the latest
// price change if there was one.
type Series struct {
	Tracked
	Price       golem.Decimal
	LastSeen    golem.Date
	Occurrences int
	Members     []int
	Change      golem.Null[PriceChange]
}

// Contains reports whether the charge at the position is a member of the series.
func (s Series) Contains(position int) bool {
	return slices.Contains(s.Members, position)
}

// holds reports whether a member of the series is the anchor payment.
func (s Series) holds(charges []Charge, anchor Anchor) bool {
	return slices.ContainsFunc(s.Members, func(member int) bool { return anchor.is(charges[member]) })
}

// NormalizeCurrency trims a currency code and upper-cases it.
func NormalizeCurrency(currency string) string {
	return strings.ToUpper(strings.TrimSpace(currency))
}

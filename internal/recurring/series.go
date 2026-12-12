package recurring

import (
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

type Frequency string

const (
	Monthly   Frequency = "monthly"
	Quarterly Frequency = "quarterly"
	Yearly    Frequency = "yearly"
)

type Pricing string

const (
	Fixed   Pricing = "fixed"
	Varying Pricing = "varying"
)

type Charge struct {
	PayeeKey string
	Currency string
	BookedOn golem.Date
	Amount   golem.Decimal
}

func (c Charge) Counts() bool {
	return c.PayeeKey != "" && !isZero(c.Amount)
}

type PriceChange struct {
	From      golem.Decimal
	To        golem.Decimal
	ChangedOn golem.Date
}

func (c PriceChange) Increased() bool {
	return compareAmounts(c.To, c.From) > 0
}

type Anchor struct {
	On     golem.Date
	Amount golem.Decimal
}

func (a Anchor) is(charge Charge) bool {
	return dayNumber(a.On) == dayNumber(charge.BookedOn) && compareAmounts(a.Amount, charge.Amount) == 0
}

type Tracked struct {
	PayeeKey  string
	Currency  string
	Frequency Frequency
	Pricing   Pricing
	Anchor    Anchor
}

func (t Tracked) payee() payeeCurrency {
	return payeeCurrency{payeeKey: t.PayeeKey, currency: NormalizeCurrency(t.Currency)}
}

type Series struct {
	Tracked
	Price       golem.Decimal
	LastSeen    golem.Date
	Occurrences int
	Members     []int
	Change      golem.Null[PriceChange]
}

func (s Series) Contains(position int) bool {
	return slices.Contains(s.Members, position)
}

func (s Series) holds(charges []Charge, anchor Anchor) bool {
	return slices.ContainsFunc(s.Members, func(member int) bool { return anchor.is(charges[member]) })
}

func NormalizeCurrency(currency string) string {
	return strings.ToUpper(strings.TrimSpace(currency))
}

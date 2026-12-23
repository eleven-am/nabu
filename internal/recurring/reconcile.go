package recurring

import (
	"slices"
	"sort"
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

// Update replaces the stored series of a row.
type Update struct {
	ID     golem.UUID
	Series Series
}

// Plan is the set of row changes that brings stored series in line with the charges.
type Plan struct {
	Updates []Update
	Creates []Series
	Deletes []golem.UUID
}

// Reconcile computes the changes needed to bring the stored rows in line with the
// charges as of today. Marked rows are followed from their anchors first and
// claim their payments; a marked row whose anchor payment is already claimed by an
// earlier marked row is deleted as a duplicate, and one whose anchor payment is
// not in the charges is left untouched. Detection then runs on the unclaimed
// payments, discards series the user dismissed, and is matched against the
// detected rows: matches are updated, new series are created, and detected rows
// with no series are deleted.
func Reconcile(charges []Charge, known []Known, today golem.Date) Plan {
	marked := followMarked(charges, known)
	plan := Plan{Updates: marked.updates, Deletes: marked.duplicates}
	plan.keepDetected(charges, known, undismissed(Detect(charges, marked.claimed, today), charges, known))
	return plan
}

// Holdings returns, for every known row, the charge positions its series holds.
// Marked rows follow their anchors and claim payments first; remaining detected
// rows follow as detection would, and dismissed rows follow over what is left.
func Holdings(charges []Charge, known []Known) map[golem.UUID][]int {
	marked := followMarked(charges, known)
	holdings := make(map[golem.UUID][]int, len(known))
	for _, update := range marked.updates {
		holdings[update.ID] = update.Series.Members
	}
	for _, row := range known {
		if _, followed := holdings[row.ID]; followed {
			continue
		}
		if row.detected() {
			holdings[row.ID] = followDetected(charges, row.Tracked, marked.claimed).Members
		} else {
			holdings[row.ID] = followUnclaimed(charges, row.Tracked, marked.claimed).Members
		}
	}
	return holdings
}

// markedSeries is the result of following every marked row: their updated series,
// the rows that duplicate an earlier one, and which charges they claimed.
type markedSeries struct {
	updates    []Update
	duplicates []golem.UUID
	claimed    []bool
}

// followMarked follows marked rows in claim order. Each followed series claims its
// payments, so later rows cannot reuse them.
func followMarked(charges []Charge, known []Known) markedSeries {
	marked := markedSeries{claimed: make([]bool, len(charges))}
	for _, row := range claimOrder(known) {
		at, booked := anchorPosition(charges, row.Tracked)
		switch {
		case !booked:
			continue
		case marked.claimed[at]:
			marked.duplicates = append(marked.duplicates, row.ID)
			continue
		}
		series := followUnclaimed(charges, row.Tracked, marked.claimed)
		for _, member := range series.Members {
			marked.claimed[member] = true
		}
		marked.updates = append(marked.updates, Update{ID: row.ID, Series: series})
	}
	return marked
}

// claimOrder lists the marked, not dismissed rows: fixed-price rows first, then
// varying-price rows, each oldest first, so fixed series claim payments before
// the looser varying ones.
func claimOrder(known []Known) []Known {
	var fixed, varying []Known
	for _, row := range oldestFirst(known) {
		switch {
		case !row.Marked || row.Dismissed:
		case row.Pricing == Varying:
			varying = append(varying, row)
		default:
			fixed = append(fixed, row)
		}
	}
	return append(fixed, varying...)
}

// undismissed removes detected series the user has dismissed: a series holding a
// dismissed row's anchor payment is removed, and so is one within 10 percent of a
// dismissed row's price for the same payee, unless a detected row already shows it.
func undismissed(chains []Series, charges []Charge, known []Known) []Series {
	return slices.DeleteFunc(chains, func(series Series) bool {
		if slices.ContainsFunc(known, func(row Known) bool { return row.Dismissed && row.anchors(series, charges) }) {
			return true
		}
		shown := slices.ContainsFunc(known, func(row Known) bool { return row.detected() && row.anchors(series, charges) })
		return !shown && slices.ContainsFunc(known, func(row Known) bool { return row.Dismissed && row.nearPriceOf(series) })
	})
}

// keepDetected adds the detected-row changes to the plan. Each series updates the
// unmatched detected row whose anchor it holds, or becomes a create; detected
// rows matched by no series are deleted.
func (p *Plan) keepDetected(charges []Charge, known []Known, chains []Series) {
	rows := slices.DeleteFunc(slices.Clone(known), func(row Known) bool { return !row.detected() })
	matched := make([]bool, len(rows))
	for _, series := range chains {
		at, found := rowOfChain(rows, matched, series, charges)
		if !found {
			p.Creates = append(p.Creates, series)
			continue
		}
		matched[at] = true
		p.Updates = append(p.Updates, Update{ID: rows[at].ID, Series: series})
	}
	for at, row := range rows {
		if !matched[at] {
			p.Deletes = append(p.Deletes, row.ID)
		}
	}
}

// rowOfChain finds the first unmatched row of the same payee and currency whose anchor the series holds.
func rowOfChain(rows []Known, matched []bool, series Series, charges []Charge) (int, bool) {
	for at, row := range rows {
		if !matched[at] && row.payee() == series.payee() && series.holds(charges, row.Anchor) {
			return at, true
		}
	}
	return 0, false
}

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

// oldestFirst returns a copy of the rows ordered by creation time, oldest first.
func oldestFirst(known []Known) []Known {
	ordered := slices.Clone(known)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].CreatedAt.Before(ordered[j].CreatedAt) })
	return ordered
}

package recurring

import (
	"slices"
	"sort"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type Known struct {
	ID golem.UUID
	Tracked
	Price     golem.Decimal
	Marked    bool
	Dismissed bool
	CreatedAt time.Time
}

func (k Known) Suppresses(series Series, charges []Charge) bool {
	return k.Dismissed && (k.anchors(series, charges) || k.nearPriceOf(series))
}

func (k Known) anchors(series Series, charges []Charge) bool {
	return k.payee() == series.payee() && series.holds(charges, k.Anchor)
}

func (k Known) nearPriceOf(series Series) bool {
	return k.payee() == series.payee() && SameAmountBand(k.Price, series.Price)
}

func (k Known) detected() bool {
	return !k.Marked && !k.Dismissed
}

type Update struct {
	ID     golem.UUID
	Series Series
}

type Plan struct {
	Updates []Update
	Creates []Series
	Deletes []golem.UUID
}

func Reconcile(charges []Charge, known []Known, today golem.Date) Plan {
	marked := followMarked(charges, known)
	plan := Plan{Updates: marked.updates, Deletes: marked.duplicates}
	plan.keepDetected(charges, known, undismissed(Detect(charges, marked.claimed, today), charges, known))
	return plan
}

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

type markedSeries struct {
	updates    []Update
	duplicates []golem.UUID
	claimed    []bool
}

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

func undismissed(chains []Series, charges []Charge, known []Known) []Series {
	return slices.DeleteFunc(chains, func(series Series) bool {
		if slices.ContainsFunc(known, func(row Known) bool { return row.Dismissed && row.anchors(series, charges) }) {
			return true
		}
		shown := slices.ContainsFunc(known, func(row Known) bool { return row.detected() && row.anchors(series, charges) })
		return !shown && slices.ContainsFunc(known, func(row Known) bool { return row.Dismissed && row.nearPriceOf(series) })
	})
}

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

func rowOfChain(rows []Known, matched []bool, series Series, charges []Charge) (int, bool) {
	for at, row := range rows {
		if !matched[at] && row.payee() == series.payee() && series.holds(charges, row.Anchor) {
			return at, true
		}
	}
	return 0, false
}

type Marking struct {
	Series   Series
	Remarked golem.Null[golem.UUID]
	Deletes  []golem.UUID
}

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

func oldestFirst(known []Known) []Known {
	ordered := slices.Clone(known)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].CreatedAt.Before(ordered[j].CreatedAt) })
	return ordered
}

package recurring

import (
	"slices"
	"sort"

	"github.com/eleven-am/golem/go/golem"
)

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
// payments and discards series the user dismissed: one holding a dismissed
// row's anchor is always discarded, and one at a near price of a dismissed row
// is discarded unless a detected row already holds it. The rest is matched
// against the detected rows: matches are updated, new series are created, and
// detected rows with no series are deleted. Detection drops series that have
// Ended, so a detected row is deleted once its series ends; that is where a
// detected series stops counting.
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

// oldestFirst returns a copy of the rows ordered by creation time, oldest first.
func oldestFirst(known []Known) []Known {
	ordered := slices.Clone(known)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].CreatedAt.Before(ordered[j].CreatedAt) })
	return ordered
}

package recurring

import (
	"sort"

	"github.com/eleven-am/golem/go/golem"
)

// nearMinPayments is the fewest payments a chain needs to be accepted on
// near-equal prices alone.
const nearMinPayments = 4

// Detect finds recurring series in the charges that no marked series has claimed.
// claimed is indexed like charges; claimed positions are ignored. Payments are
// grouped by payee and currency, then each group is searched newest payment
// first: every unused payment is tried as a seed and, if the chain walked from it
// qualifies, its members are used up so no payment belongs to two series. A
// series whose last payment is too old (see StandingOf, Ended) is dropped. The
// result is ordered by price descending, then payee key, currency, and most
// recent payment first.
func Detect(charges []Charge, claimed []bool, today golem.Date) []Series {
	var detected []Series
	for _, history := range unclaimedHistories(charges, claimed) {
		detected = append(detected, history.detect(today)...)
	}
	sortSeries(detected)
	return detected
}

// detect finds every qualifying series in one payee and currency history, newest
// seed first, dropping series that have already ended as of today.
func (h payeeHistory) detect(today golem.Date) []Series {
	available := h.everyPayment()
	var found []Series
	for seed := len(h.paid) - 1; seed >= 0; seed-- {
		if !available[seed] {
			continue
		}
		detected, qualified := h.qualify(seed, available)
		if !qualified {
			continue
		}
		for _, member := range detected.run.members {
			available[member] = false
		}
		series := detected.series()
		if StandingOf(series.LastSeen, series.Frequency, today) != Ended {
			found = append(found, series)
		}
	}
	return found
}

// detection is a qualified chain together with the walker that produced it and
// the payment (anchor) that identifies the series.
type detection struct {
	walker walker
	run    chain
	anchor int
}

// qualify walks from the seed under each schedule in turn (monthly, quarterly,
// yearly) with fixed pricing and returns the first walk that qualifies. The
// anchor is the seed, or the first payment of the run when the walk had to be
// trimmed. It reports false when no schedule qualifies.
func (h payeeHistory) qualify(seed int, available []bool) (detection, bool) {
	for _, rule := range schedules {
		w := walker{history: h, available: available, rule: rule, pricing: Fixed}
		if run, trimmed, qualified := h.detectedRun(w.walk(seed), rule, available); qualified {
			anchor := seed
			if trimmed {
				anchor = run.members[0]
			}
			return detection{walker: w, run: run, anchor: anchor}, true
		}
	}
	return detection{}, false
}

// detectedRun decides which part of a walked chain is a detected series. A chain
// that is an exact chain or a near chain is kept whole. Otherwise the chain is
// trimmed to its clean run (see cleanRunStart) and kept only if that run is an
// exact chain. The booleans report whether the chain was trimmed and whether it
// qualified.
func (h payeeHistory) detectedRun(walked chain, rule schedule, available []bool) (chain, bool, bool) {
	if h.exactChain(walked, rule, available) || nearChain(walked, available) {
		return walked, false, true
	}
	run := walked.from(h.cleanRunStart(walked, rule, available))
	return run, true, h.exactChain(run, rule, available)
}

// series builds the Series for a detection, anchored on its anchor payment.
func (d detection) series() Series {
	return d.walker.series(d.run, d.walker.history.trackedFrom(d.anchor, d.walker.rule))
}

// trackedFrom describes a fixed-price series of the rule's frequency for this
// payee and currency, anchored on the payment at the given position.
func (h payeeHistory) trackedFrom(anchor int, rule schedule) Tracked {
	return Tracked{
		PayeeKey:  h.payee.payeeKey,
		Currency:  h.payee.currency,
		Frequency: rule.frequency,
		Pricing:   Fixed,
		Anchor:    Anchor{On: h.paid[anchor].BookedOn, Amount: h.paid[anchor].Amount},
	}
}

// exactChain reports whether a walked chain is a series on exact prices: every
// payment was paid at its chain price with no similar-priced payment in between
// (cleanRunStart is 0), a run without missed periods reaches the schedule's
// minimum payment count (3 for monthly and quarterly, 2 for yearly), and, for a
// two-payment chain, the gap fits the schedule's pair rule.
func (h payeeHistory) exactChain(walked chain, rule schedule, available []bool) bool {
	return h.cleanRunStart(walked, rule, available) == 0 &&
		walked.longestRegularRun() >= rule.minPayments &&
		h.pairHolds(walked, rule)
}

// pairHolds applies the pair rule to a two-payment chain: a schedule with an
// anniversary window (yearly, 358 to 372 days) requires the gap to fall within
// it. Chains of other lengths and schedules without the window always pass.
func (h payeeHistory) pairHolds(walked chain, rule schedule) bool {
	return len(walked.members) != 2 || rule.pairHolds(h.day(walked.members[1])-h.day(walked.members[0]))
}

// nearChain reports whether a chain qualifies on near-equal prices: at least 4
// payments, joined only by exact or near links (no price changes, no varying
// links), no missed period, and no other unused payment between its first and last.
func nearChain(walked chain, available []bool) bool {
	return len(walked.members) >= nearMinPayments &&
		walked.onlyLinks(linkExact, linkNear) &&
		!walked.missesAPeriod() &&
		walked.quietWithin(available)
}

// cleanRunStart returns the index of the first member of the newest clean run in
// a chain, scanning from the newest member back. A run is cut after a member that
// was not paid at its chain price, and before a member when an unused payment
// between it and its predecessor matches either of their prices. It returns 0
// when the whole chain is clean.
func (h payeeHistory) cleanRunStart(walked chain, rule schedule, available []bool) int {
	for i := len(walked.members) - 1; i >= 0; i-- {
		if !h.paidAtPrice(walked, i) {
			return i + 1
		}
		if i > 0 && h.similarPriceBetween(walked, i, rule, available) {
			return i
		}
	}
	return 0
}

// paidAtPrice reports whether chain member i was paid exactly its chain price.
func (h payeeHistory) paidAtPrice(walked chain, i int) bool {
	return compareAmounts(h.paid[walked.members[i]].Amount, walked.prices[i]) == 0
}

// similarPriceBetween reports whether an unused payment lying between chain
// members i-1 and i matches the price of either member (exactly, or within the
// rule's near-price band when the rule allows it).
func (h payeeHistory) similarPriceBetween(walked chain, i int, rule schedule, available []bool) bool {
	for at := walked.members[i-1] + 1; at < walked.members[i]; at++ {
		amount := h.paid[at].Amount
		if available[at] && (rule.matchesPrice(walked.prices[i-1], amount) || rule.matchesPrice(walked.prices[i], amount)) {
			return true
		}
	}
	return false
}

// quietWithin reports whether every unused payment between the chain's first and
// last member belongs to the chain.
func (c chain) quietWithin(available []bool) bool {
	first, last := c.members[0], c.members[len(c.members)-1]
	for at := first + 1; at < last; at++ {
		if available[at] && !c.has(at) {
			return false
		}
	}
	return true
}

// sortSeries orders series by price descending, then payee key, currency, and
// most recent payment first.
func sortSeries(series []Series) {
	sort.SliceStable(series, func(i, j int) bool {
		if byPrice := compareAmounts(series[i].Price, series[j].Price); byPrice != 0 {
			return byPrice > 0
		}
		if series[i].PayeeKey != series[j].PayeeKey {
			return series[i].PayeeKey < series[j].PayeeKey
		}
		if series[i].Currency != series[j].Currency {
			return series[i].Currency < series[j].Currency
		}
		return dayNumber(series[i].LastSeen) > dayNumber(series[j].LastSeen)
	})
}

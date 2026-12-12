package recurring

import (
	"sort"

	"github.com/eleven-am/golem/go/golem"
)

const nearMinPayments = 4

func Detect(charges []Charge, claimed []bool, today golem.Date) []Series {
	var detected []Series
	for _, history := range unclaimedHistories(charges, claimed) {
		detected = append(detected, history.detect(today)...)
	}
	sortSeries(detected)
	return detected
}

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

type detection struct {
	walker walker
	run    chain
	anchor int
}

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

func (h payeeHistory) detectedRun(walked chain, rule schedule, available []bool) (chain, bool, bool) {
	if h.exactChain(walked, rule, available) || nearChain(walked, available) {
		return walked, false, true
	}
	run := walked.from(h.cleanRunStart(walked, rule, available))
	return run, true, h.exactChain(run, rule, available)
}

func (d detection) series() Series {
	return d.walker.series(d.run, d.walker.history.trackedFrom(d.anchor, d.walker.rule))
}

func (h payeeHistory) trackedFrom(anchor int, rule schedule) Tracked {
	return Tracked{
		PayeeKey:  h.payee.payeeKey,
		Currency:  h.payee.currency,
		Frequency: rule.frequency,
		Pricing:   Fixed,
		Anchor:    Anchor{On: h.paid[anchor].BookedOn, Amount: h.paid[anchor].Amount},
	}
}

func (h payeeHistory) exactChain(walked chain, rule schedule, available []bool) bool {
	return h.cleanRunStart(walked, rule, available) == 0 &&
		walked.longestRegularRun() >= rule.minPayments &&
		h.pairHolds(walked, rule)
}

func (h payeeHistory) pairHolds(walked chain, rule schedule) bool {
	return len(walked.members) != 2 || rule.pairHolds(h.day(walked.members[1])-h.day(walked.members[0]))
}

func nearChain(walked chain, available []bool) bool {
	return len(walked.members) >= nearMinPayments &&
		walked.onlyLinks(linkExact, linkNear) &&
		!walked.missesAPeriod() &&
		walked.quietWithin(available)
}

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

func (h payeeHistory) paidAtPrice(walked chain, i int) bool {
	return compareAmounts(h.paid[walked.members[i]].Amount, walked.prices[i]) == 0
}

func (h payeeHistory) similarPriceBetween(walked chain, i int, rule schedule, available []bool) bool {
	for at := walked.members[i-1] + 1; at < walked.members[i]; at++ {
		amount := h.paid[at].Amount
		if available[at] && (rule.matchesPrice(walked.prices[i-1], amount) || rule.matchesPrice(walked.prices[i], amount)) {
			return true
		}
	}
	return false
}

func (c chain) quietWithin(available []bool) bool {
	first, last := c.members[0], c.members[len(c.members)-1]
	for at := first + 1; at < last; at++ {
		if available[at] && !c.has(at) {
			return false
		}
	}
	return true
}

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

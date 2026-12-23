package recurring

// varyingMinPayments is the fewest payments a series needs to be inferred as varying-price.
const varyingMinPayments = 3

// Follow rebuilds the series for a tracked payment from the charges, walking from
// its anchor with the tracked frequency and pricing and no payments claimed. If
// the anchor charge is not found, or the frequency is unknown, it returns an
// empty Series carrying only the tracked identity.
func Follow(charges []Charge, tracked Tracked) Series {
	return followUnclaimed(charges, tracked, make([]bool, len(charges)))
}

// followUnclaimed follows a tracked series over the payments not yet claimed,
// keeping the whole walked chain.
func followUnclaimed(charges []Charge, tracked Tracked, claimed []bool) Series {
	w, walked, found := walkFromAnchor(charges, tracked, claimed)
	if !found {
		return Series{Tracked: tracked}
	}
	return w.series(walked, tracked)
}

// followDetected follows a tracked series the way detection would: the walked
// chain is reduced to the part detection accepts (see detectedRun), or kept whole
// when none of it qualifies.
func followDetected(charges []Charge, tracked Tracked, claimed []bool) Series {
	w, walked, found := walkFromAnchor(charges, tracked, claimed)
	if !found {
		return Series{Tracked: tracked}
	}
	if run, _, qualified := w.history.detectedRun(walked, w.rule, w.available); qualified {
		return w.series(run, tracked)
	}
	return w.series(walked, tracked)
}

// walkFromAnchor walks the chain through the tracked anchor. It reports false
// when the anchor is missing, already claimed, or the frequency is unknown.
func walkFromAnchor(charges []Charge, tracked Tracked, claimed []bool) (walker, chain, bool) {
	w, start, found := walkerAt(charges, tracked, claimed)
	if !found || !w.available[start] {
		return walker{}, chain{}, false
	}
	return w, w.walk(start), true
}

// InferPricing decides whether a user-marked payment is a fixed or varying price.
// It is Fixed when the anchor is not in the history or the frequency is
// unknown, and whenever a fixed-price walk from the anchor finds any other
// payment. Only when the anchor stands alone does it try a varying walk, and it
// is Varying only if that walk finds at least 3 payments with no unused payment
// left between them.
func InferPricing(charges []Charge, payeeKey, currency string, frequency Frequency, anchor Anchor) Pricing {
	w, start, found := walkerAt(charges, Tracked{PayeeKey: payeeKey, Currency: currency, Frequency: frequency, Pricing: Fixed, Anchor: anchor}, make([]bool, len(charges)))
	if !found || len(w.walk(start).members) != 1 {
		return Fixed
	}
	w.pricing = Varying
	if varying := w.walk(start); len(varying.members) < varyingMinPayments || !varying.quietWithin(w.available) {
		return Fixed
	}
	return Varying
}

// anchorPosition returns the position in charges of the tracked anchor payment,
// if it exists.
func anchorPosition(charges []Charge, tracked Tracked) (int, bool) {
	history := historyOf(charges, tracked.payee())
	at, found := history.find(tracked.Anchor)
	if !found {
		return 0, false
	}
	return history.positions[at], true
}

// walkerAt prepares a walker for the tracked payee, currency, frequency and
// pricing over the unclaimed payments, and returns the anchor's index in the
// payee history. It reports false when the frequency is unknown or the anchor
// is not in the history.
func walkerAt(charges []Charge, tracked Tracked, claimed []bool) (walker, int, bool) {
	rule, err := scheduleOf(tracked.Frequency)
	if err != nil {
		return walker{}, 0, false
	}
	history := historyOf(charges, tracked.payee())
	start, found := history.find(tracked.Anchor)
	return walker{history: history, available: history.unclaimed(claimed), rule: rule, pricing: tracked.Pricing}, start, found
}

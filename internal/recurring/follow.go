package recurring

const varyingMinPayments = 3

func Follow(charges []Charge, tracked Tracked) Series {
	return followUnclaimed(charges, tracked, make([]bool, len(charges)))
}

func followUnclaimed(charges []Charge, tracked Tracked, claimed []bool) Series {
	w, walked, found := walkFromAnchor(charges, tracked, claimed)
	if !found {
		return Series{Tracked: tracked}
	}
	return w.series(walked, tracked)
}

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

func walkFromAnchor(charges []Charge, tracked Tracked, claimed []bool) (walker, chain, bool) {
	w, start, found := walkerAt(charges, tracked, claimed)
	if !found || !w.available[start] {
		return walker{}, chain{}, false
	}
	return w, w.walk(start), true
}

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

func anchorPosition(charges []Charge, tracked Tracked) (int, bool) {
	history := historyOf(charges, tracked.payee())
	at, found := history.find(tracked.Anchor)
	if !found {
		return 0, false
	}
	return history.positions[at], true
}

func walkerAt(charges []Charge, tracked Tracked, claimed []bool) (walker, int, bool) {
	rule, err := scheduleOf(tracked.Frequency)
	if err != nil {
		return walker{}, 0, false
	}
	history := historyOf(charges, tracked.payee())
	start, found := history.find(tracked.Anchor)
	return walker{history: history, available: history.unclaimed(claimed), rule: rule, pricing: tracked.Pricing}, start, found
}

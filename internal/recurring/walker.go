package recurring

import (
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// link says how a payment relates to the one before it in a chain.
type link int

const (
	// linkExact is a payment at the same amount.
	linkExact link = iota + 1
	// linkNear is a payment within the near-price band of the previous amount.
	linkNear
	// linkPriceChange is a payment at a new price accepted as a price change.
	linkPriceChange
	// linkVarying is a payment accepted on timing alone in a varying-price series.
	linkVarying
)

// join describes how one member connects to the next: by which link, and whether a period was skipped.
type join struct {
	link   link
	missed bool
}

// chain is a run of payments walked in date order. members are indexes into the
// payee history, prices the price in force at each member, and joins[i] links
// members[i] to members[i+1].
type chain struct {
	members []int
	prices  []golem.Decimal
	joins   []join
}

// has reports whether the history index is a member.
func (c chain) has(at int) bool {
	return slices.Contains(c.members, at)
}

// add appends a member and the price in force at it.
func (c *chain) add(at int, price golem.Decimal) {
	c.members = append(c.members, at)
	c.prices = append(c.prices, price)
}

// from returns the part of the chain starting at the member index.
func (c chain) from(first int) chain {
	return chain{members: c.members[first:], prices: c.prices[first:], joins: c.joins[min(first, len(c.joins)):]}
}

// onlyLinks reports whether every join uses one of the allowed links.
func (c chain) onlyLinks(allowed ...link) bool {
	for _, joined := range c.joins {
		if !slices.Contains(allowed, joined.link) {
			return false
		}
	}
	return true
}

// missesAPeriod reports whether any join skips a period.
func (c chain) missesAPeriod() bool {
	return slices.ContainsFunc(c.joins, func(joined join) bool { return joined.missed })
}

// endsOnPriceChange reports whether the final join is a price change.
func (c chain) endsOnPriceChange() bool {
	return len(c.joins) > 0 && c.joins[len(c.joins)-1].link == linkPriceChange
}

// longestRegularRun returns the most payments in a row with no skipped period.
// A skipped period starts a new run.
func (c chain) longestRegularRun() int {
	longest, run := 1, 1
	for _, joined := range c.joins {
		run++
		if joined.missed {
			run = 1
		}
		longest = max(longest, run)
	}
	return longest
}

// direction is the way a walk moves through the history.
type direction int

const (
	backward direction = -1
	forward  direction = 1
)

// step is one payment added to a walk, with the price then in force and its join.
type step struct {
	at    int
	price golem.Decimal
	join  join
}

// walker follows one payee's history by schedule. available masks the payments
// that may still be used; rule is the frequency's timing; pricing says whether
// amounts must match.
type walker struct {
	history   payeeHistory
	available []bool
	rule      schedule
	pricing   Pricing
}

// walk builds the chain through the start payment, extending it backward and
// forward until no payment fits.
func (w walker) walk(start int) chain {
	earlier, later := w.steps(start, backward), w.steps(start, forward)
	var walked chain
	for i := len(earlier) - 1; i >= 0; i-- {
		walked.add(earlier[i].at, earlier[i].price)
		walked.joins = append(walked.joins, earlier[i].join)
	}
	walked.add(start, w.history.paid[start].Amount)
	for _, next := range later {
		walked.joins = append(walked.joins, next.join)
		walked.add(next.at, next.price)
	}
	return walked
}

// steps follows the schedule from the start payment in one direction until nothing fits.
func (w walker) steps(start int, dir direction) []step {
	var taken []step
	from, price := start, w.history.paid[start].Amount
	for {
		next, found := w.next(from, price, dir)
		if !found {
			return taken
		}
		taken = append(taken, next...)
		last := next[len(next)-1]
		from, price = last.at, last.price
	}
}

// next finds the payments that follow from a payment in one direction. In order of
// preference: a payment one period away in the regular window at the current price;
// a payment two periods away in the missed window, with any late payment in
// between kept (see missedPeriod); a price change one period away; a price change
// two periods away, marked as skipping a period. It reports false when none fit.
func (w walker) next(from int, price golem.Decimal, dir direction) ([]step, bool) {
	if onTime, found := w.atPrice(from, price, dir, 1, w.rule.regular); found {
		return []step{onTime}, true
	}
	if afterMissed, found := w.atPrice(from, price, dir, 2, w.rule.missed); found {
		return w.missedPeriod(from, afterMissed, price, dir), true
	}
	if changed, found := w.priceChange(from, dir, 1, w.rule.regular); found {
		return []step{changed}, true
	}
	changed, found := w.priceChange(from, dir, 2, w.rule.missed)
	changed.join.missed = true
	return []step{changed}, found
}

// atPrice looks in the span for the payment continuing the current price. For
// varying pricing any payment qualifies, the one nearest the expected day. For fixed
// pricing, an exact amount is preferred; failing that, a near amount (the nearest
// in price, then in date) where the rule allows near prices, which becomes a price
// change when it satisfies the price-change tests.
func (w walker) atPrice(from int, price golem.Decimal, dir direction, periods int, span window) (step, bool) {
	candidates := w.within(from, dir, span)
	if len(candidates) == 0 {
		return step{}, false
	}
	closer := w.closerTo(w.rule.expectedDay(w.history.paid[from].BookedOn, int(dir)*periods))
	if w.pricing == Varying {
		at := best(candidates, closer)
		return step{at: at, price: w.history.paid[at].Amount, join: join{link: linkVarying}}, true
	}
	if exact := w.where(candidates, func(at int) bool { return compareAmounts(w.history.paid[at].Amount, price) == 0 }); len(exact) > 0 {
		return step{at: best(exact, closer), price: price, join: join{link: linkExact}}, true
	}
	if near := w.where(candidates, func(at int) bool { return w.rule.nearPrice(price, w.history.paid[at].Amount) }); len(near) > 0 {
		at := best(near, w.nearerPrice(price, closer))
		if w.priceChangesBetween(from, at, dir) {
			return w.priceChangeTo(at), true
		}
		return step{at: at, price: price, join: join{link: linkNear}}, true
	}
	return step{}, false
}

// missedPeriod handles a payment found two periods away. If an unclaimed payment
// fits as a late payment in between, both are taken and no period counts as
// missed; otherwise the payment is taken and its join is marked as skipping a period.
func (w walker) missedPeriod(from int, afterMissed step, price golem.Decimal, dir direction) []step {
	late, found := w.lateBetween(from, afterMissed.at, price, dir)
	if !found {
		afterMissed.join.missed = true
		return []step{afterMissed}
	}
	link := linkNear
	if compareAmounts(w.history.paid[late].Amount, price) == 0 {
		link = linkExact
	}
	return []step{{at: late, price: price, join: join{link: link}}, afterMissed}
}

// lateBetween finds a payment that was merely late: one that falls between the
// two payments at a gap in the missed window from either, less than two periods
// after the earlier one and before the later one, at the same or a near price.
// It picks the one nearest one period after the earlier payment. Never applies to varying pricing.
func (w walker) lateBetween(from, to int, price golem.Decimal, dir direction) (int, bool) {
	if w.pricing == Varying {
		return 0, false
	}
	earlier, later := from, to
	if dir == backward {
		earlier, later = to, from
	}
	twoPeriodsOn := w.rule.expectedDay(w.history.paid[earlier].BookedOn, 2)
	late := w.where(w.within(earlier, forward, w.rule.following()), func(at int) bool {
		day := w.history.day(at)
		paidLate := w.rule.missed.holds(day-w.history.day(earlier)) || w.rule.missed.holds(w.history.day(later)-day)
		return paidLate && day < twoPeriodsOn && day < w.history.day(later) && w.rule.matchesPrice(price, w.history.paid[at].Amount)
	})
	if len(late) == 0 {
		return 0, false
	}
	return best(late, w.closerTo(w.rule.expectedDay(w.history.paid[earlier].BookedOn, 1))), true
}

// priceChange looks in the span for a payment at a different price that passes the
// price-change tests, choosing the one nearest the expected day.
func (w walker) priceChange(from int, dir direction, periods int, span window) (step, bool) {
	changed := w.where(w.within(from, dir, span), func(at int) bool { return w.priceChangesBetween(from, at, dir) })
	if len(changed) == 0 {
		return step{}, false
	}
	return w.priceChangeTo(best(changed, w.closerTo(w.rule.expectedDay(w.history.paid[from].BookedOn, int(dir)*periods)))), true
}

// priceChangeTo makes a price-change step to the payment.
func (w walker) priceChangeTo(at int) step {
	return step{at: at, price: w.history.paid[at].Amount, join: join{link: linkPriceChange}}
}

// priceChangesBetween reports whether the amount moving between the two payments
// is a real price change. Going forward, the old price must have held (see
// oldPriceHeld), the new price must stand (see newPriceStands), the old amount must
// not recur within the following window after the old payment, and the new
// amount must not occur before the new payment in the window. Going backward, the test is
// applied the other way round and a forward walk from the earlier payment must
// reach the later one.
func (w walker) priceChangesBetween(from, to int, dir direction) bool {
	if dir == backward {
		return w.priceChangesBetween(to, from, forward) && w.nextChargeAfter(to, from)
	}
	oldPrice, newPrice := from, to
	return w.oldPriceHeld(oldPrice, newPrice) && w.newPriceStands(newPrice, oldPrice) &&
		!w.repeated(oldPrice, forward, w.rule.following()) && !w.repeated(newPrice, backward, w.rule.following())
}

// oldPriceHeld reports whether the old price was established: it repeated in the
// regular window before, or the new price follows in the regular window and the old
// price was itself a change from a repeated price.
func (w walker) oldPriceHeld(oldPrice, newPrice int) bool {
	return w.repeated(oldPrice, backward, w.rule.regular) ||
		(w.rule.regular.holds(w.history.day(newPrice)-w.history.day(oldPrice)) && w.changedFromARepeatedPrice(oldPrice))
}

// changedFromARepeatedPrice reports whether the payment is a change from an
// earlier price that had been repeated.
func (w walker) changedFromARepeatedPrice(at int) bool {
	return slices.ContainsFunc(w.within(at, backward, w.rule.regular), func(earlier int) bool {
		return w.repeated(earlier, backward, w.rule.regular) && w.priceChangesBetween(earlier, at, forward)
	})
}

// nextChargeAfter reports whether a forward step from the earlier payment lands on the later one.
func (w walker) nextChargeAfter(earlier, later int) bool {
	taken, found := w.next(earlier, w.history.paid[earlier].Amount, forward)
	return found && slices.ContainsFunc(taken, func(next step) bool { return next.at == later })
}

// newPriceStands reports whether the new price is established: it repeats in the
// regular window after, or the old price does not come back in that window.
func (w walker) newPriceStands(newPrice, oldPrice int) bool {
	return w.repeated(newPrice, forward, w.rule.regular) || !w.paysWithin(newPrice, forward, w.rule.regular, w.history.paid[oldPrice].Amount)
}

// within returns the available payments whose day gap from the payment, in the direction, is inside the window.
func (w walker) within(from int, dir direction, span window) []int {
	var candidates []int
	for at := range w.history.paid {
		if w.available[at] && span.holds(int64(dir)*(w.history.day(at)-w.history.day(from))) {
			candidates = append(candidates, at)
		}
	}
	return candidates
}

// where returns the candidates for which keep is true.
func (w walker) where(candidates []int, keep func(at int) bool) []int {
	var kept []int
	for _, at := range candidates {
		if keep(at) {
			kept = append(kept, at)
		}
	}
	return kept
}

// repeated reports whether the payment's exact amount is paid again within the window in the direction.
func (w walker) repeated(first int, dir direction, span window) bool {
	return w.paysWithin(first, dir, span, w.history.paid[first].Amount)
}

// paysWithin reports whether an available payment of exactly the amount lies within the window in the direction.
func (w walker) paysWithin(from int, dir direction, span window, amount golem.Decimal) bool {
	return slices.ContainsFunc(w.within(from, dir, span), func(at int) bool {
		return compareAmounts(w.history.paid[at].Amount, amount) == 0
	})
}

// distance returns how many days the payment is from the expected day.
func (w walker) distance(at int, expected int64) int64 {
	gap := w.history.day(at) - expected
	if gap < 0 {
		return -gap
	}
	return gap
}

// closerTo returns an ordering that prefers the payment nearer the expected day.
func (w walker) closerTo(expected int64) func(a, b int) bool {
	return func(a, b int) bool { return w.distance(a, expected) < w.distance(b, expected) }
}

// nearerPrice returns an ordering that prefers the payment nearer the price and
// breaks ties with the given date ordering.
func (w walker) nearerPrice(price golem.Decimal, closer func(a, b int) bool) func(a, b int) bool {
	return func(a, b int) bool {
		if byPrice := relativeDifference(w.history.paid[a].Amount, price).Cmp(relativeDifference(w.history.paid[b].Amount, price)); byPrice != 0 {
			return byPrice < 0
		}
		return closer(a, b)
	}
}

// best returns the preferred candidate; the first wins ties. candidates must not be empty.
func best(candidates []int, better func(a, b int) bool) int {
	chosen := candidates[0]
	for _, candidate := range candidates[1:] {
		if better(candidate, chosen) {
			chosen = candidate
		}
	}
	return chosen
}

// series builds the Series for a walked chain: the confirmed price, the last
// payment's date, member count and positions, and the latest price change.
func (w walker) series(walked chain, tracked Tracked) Series {
	last := len(walked.members) - 1
	return Series{
		Tracked:     tracked,
		Price:       w.confirmedPrice(walked),
		LastSeen:    w.history.paid[walked.members[last]].BookedOn,
		Occurrences: len(walked.members),
		Members:     w.history.positionsOf(walked.members),
		Change:      w.lastPriceChange(walked),
	}
}

// confirmedPrice returns the price a series is taken to charge now. For fixed
// pricing not ending on a price change, it is the newest amount paid twice in a
// row; otherwise, or if none was, the price in force at the last payment.
func (w walker) confirmedPrice(walked chain) golem.Decimal {
	last := len(walked.members) - 1
	if w.pricing == Fixed && !walked.endsOnPriceChange() {
		for i := last; i > 0; i-- {
			if amount := w.history.paid[walked.members[i]].Amount; compareAmounts(amount, w.history.paid[walked.members[i-1]].Amount) == 0 {
				return amount
			}
		}
	}
	return walked.prices[last]
}

// lastPriceChange returns the newest price change in the chain, if any, with its
// old and new price and the date of the first payment at the new price.
func (w walker) lastPriceChange(walked chain) golem.Null[PriceChange] {
	for i := len(walked.joins) - 1; i >= 0; i-- {
		if walked.joins[i].link == linkPriceChange {
			return golem.Null[PriceChange]{Valid: true, Value: PriceChange{
				From:      walked.prices[i],
				To:        walked.prices[i+1],
				ChangedOn: w.history.paid[walked.members[i+1]].BookedOn,
			}}
		}
	}
	return golem.Null[PriceChange]{}
}

package recurring

import (
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

type link int

const (
	linkExact link = iota + 1
	linkNear
	linkPriceChange
	linkVarying
)

type join struct {
	link   link
	missed bool
}

type chain struct {
	members []int
	prices  []golem.Decimal
	joins   []join
}

func (c chain) has(at int) bool {
	return slices.Contains(c.members, at)
}

func (c *chain) add(at int, price golem.Decimal) {
	c.members = append(c.members, at)
	c.prices = append(c.prices, price)
}

func (c chain) from(first int) chain {
	return chain{members: c.members[first:], prices: c.prices[first:], joins: c.joins[min(first, len(c.joins)):]}
}

func (c chain) onlyLinks(allowed ...link) bool {
	for _, joined := range c.joins {
		if !slices.Contains(allowed, joined.link) {
			return false
		}
	}
	return true
}

func (c chain) missesAPeriod() bool {
	return slices.ContainsFunc(c.joins, func(joined join) bool { return joined.missed })
}

func (c chain) endsOnPriceChange() bool {
	return len(c.joins) > 0 && c.joins[len(c.joins)-1].link == linkPriceChange
}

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

type direction int

const (
	backward direction = -1
	forward  direction = 1
)

type step struct {
	at    int
	price golem.Decimal
	join  join
}

type walker struct {
	history   payeeHistory
	available []bool
	rule      schedule
	pricing   Pricing
}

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

func (w walker) priceChange(from int, dir direction, periods int, span window) (step, bool) {
	changed := w.where(w.within(from, dir, span), func(at int) bool { return w.priceChangesBetween(from, at, dir) })
	if len(changed) == 0 {
		return step{}, false
	}
	return w.priceChangeTo(best(changed, w.closerTo(w.rule.expectedDay(w.history.paid[from].BookedOn, int(dir)*periods)))), true
}

func (w walker) priceChangeTo(at int) step {
	return step{at: at, price: w.history.paid[at].Amount, join: join{link: linkPriceChange}}
}

func (w walker) priceChangesBetween(from, to int, dir direction) bool {
	if dir == backward {
		return w.priceChangesBetween(to, from, forward) && w.nextChargeAfter(to, from)
	}
	oldPrice, newPrice := from, to
	return w.oldPriceHeld(oldPrice, newPrice) && w.newPriceStands(newPrice, oldPrice) &&
		!w.repeated(oldPrice, forward, w.rule.following()) && !w.repeated(newPrice, backward, w.rule.following())
}

func (w walker) oldPriceHeld(oldPrice, newPrice int) bool {
	return w.repeated(oldPrice, backward, w.rule.regular) ||
		(w.rule.regular.holds(w.history.day(newPrice)-w.history.day(oldPrice)) && w.changedFromARepeatedPrice(oldPrice))
}

func (w walker) changedFromARepeatedPrice(at int) bool {
	return slices.ContainsFunc(w.within(at, backward, w.rule.regular), func(earlier int) bool {
		return w.repeated(earlier, backward, w.rule.regular) && w.priceChangesBetween(earlier, at, forward)
	})
}

func (w walker) nextChargeAfter(earlier, later int) bool {
	taken, found := w.next(earlier, w.history.paid[earlier].Amount, forward)
	return found && slices.ContainsFunc(taken, func(next step) bool { return next.at == later })
}

func (w walker) newPriceStands(newPrice, oldPrice int) bool {
	return w.repeated(newPrice, forward, w.rule.regular) || !w.paysWithin(newPrice, forward, w.rule.regular, w.history.paid[oldPrice].Amount)
}

func (w walker) within(from int, dir direction, span window) []int {
	var candidates []int
	for at := range w.history.paid {
		if w.available[at] && span.holds(int64(dir)*(w.history.day(at)-w.history.day(from))) {
			candidates = append(candidates, at)
		}
	}
	return candidates
}

func (w walker) where(candidates []int, keep func(at int) bool) []int {
	var kept []int
	for _, at := range candidates {
		if keep(at) {
			kept = append(kept, at)
		}
	}
	return kept
}

func (w walker) repeated(first int, dir direction, span window) bool {
	return w.paysWithin(first, dir, span, w.history.paid[first].Amount)
}

func (w walker) paysWithin(from int, dir direction, span window, amount golem.Decimal) bool {
	return slices.ContainsFunc(w.within(from, dir, span), func(at int) bool {
		return compareAmounts(w.history.paid[at].Amount, amount) == 0
	})
}

func (w walker) distance(at int, expected int64) int64 {
	gap := w.history.day(at) - expected
	if gap < 0 {
		return -gap
	}
	return gap
}

func (w walker) closerTo(expected int64) func(a, b int) bool {
	return func(a, b int) bool { return w.distance(a, expected) < w.distance(b, expected) }
}

func (w walker) nearerPrice(price golem.Decimal, closer func(a, b int) bool) func(a, b int) bool {
	return func(a, b int) bool {
		if byPrice := relativeDifference(w.history.paid[a].Amount, price).Cmp(relativeDifference(w.history.paid[b].Amount, price)); byPrice != 0 {
			return byPrice < 0
		}
		return closer(a, b)
	}
}

func best(candidates []int, better func(a, b int) bool) int {
	chosen := candidates[0]
	for _, candidate := range candidates[1:] {
		if better(candidate, chosen) {
			chosen = candidate
		}
	}
	return chosen
}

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

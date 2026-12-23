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

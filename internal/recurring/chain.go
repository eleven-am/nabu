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

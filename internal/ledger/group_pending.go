package ledger

import "slices"

func (book *book) pendingTwins(clusters []cluster) []int {
	home := make([]int, len(book.records))
	for n, c := range clusters {
		for _, i := range c.members {
			home[i] = n
		}
	}
	twins := make([]int, len(clusters))
	claims := make([]int, len(clusters))
	for n, c := range clusters {
		twins[n] = book.bookedTwin(c, clusters, home)
		if twins[n] != -1 {
			claims[twins[n]]++
		}
	}
	for n, twin := range twins {
		if twin != -1 && claims[twin] > 1 {
			twins[n] = -1
		}
	}
	return twins
}

func (book *book) foldPendingTwins(clusters []cluster) []cluster {
	folded := make([]bool, len(clusters))
	for n, twin := range book.pendingTwins(clusters) {
		if twin != -1 {
			clusters[twin].members = slices.Concat(clusters[twin].members, clusters[n].members)
			folded[n] = true
		}
	}
	var kept []cluster
	for n, c := range clusters {
		if !folded[n] {
			kept = append(kept, c)
		}
	}
	return kept
}

func (book *book) bookedTwin(c cluster, clusters []cluster, home []int) int {
	if len(c.members) != 1 || !book.awaitsBooking(c.members[0]) {
		return -1
	}
	pending := c.members[0]
	closest := map[int]int{}
	for _, j := range book.sameMoneyAs(pending) {
		gap, twin := book.bookedLater(pending, j)
		if !twin || clusters[home[j]].netted {
			continue
		}
		if known, seen := closest[home[j]]; !seen || gap < known {
			closest[home[j]] = gap
		}
	}
	best, bestGap, tied := -1, 0, false
	for n, gap := range closest {
		switch {
		case best == -1 || gap < bestGap:
			best, bestGap, tied = n, gap, false
		case gap == bestGap:
			tied = true
		}
	}
	if tied {
		return -1
	}
	return best
}

func (book *book) awaitsBooking(i int) bool {
	return book.records[i].Status == Pending && !book.facts[i].apart
}

func (book *book) bookedLater(pending, j int) (int, bool) {
	waiting, booked := book.records[pending], book.records[j]
	gap := int(booked.EffectiveDate.Sub(waiting.EffectiveDate).Hours() / 24)
	return gap, booked.Status == Booked && !book.facts[j].apart && booked.Direction == waiting.Direction &&
		book.facts[pending].payee.sameOrTruncated(book.facts[j].payee) && gap >= 0 && gap <= PendingTwinDays && book.bookedOnLinkedAccount(pending, j)
}

func (book *book) bookedOnLinkedAccount(pending, j int) bool {
	if book.records[pending].AccountID == book.records[j].AccountID {
		return true
	}
	return book.accountType(pending) == CurrentAccount && book.accountType(j) == CardAccount && book.sameConnection(pending, j)
}

func (book *book) cardFirst(group []int) []int {
	card := slices.IndexFunc(group, func(i int) bool { return book.accountType(i) == CardAccount })
	if card == -1 {
		return group
	}
	return faceFirst(group, group[card])
}

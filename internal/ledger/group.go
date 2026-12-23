package ledger

import "slices"

const (
	moveWindowDays        = 3
	cardMoveWindowDays    = 7
	bookingDateDays       = 3
	reversalWindowDays    = 1
	returnedDebitDays     = 7
	repaymentWindowMonths = 12
	minTruncatedKeyLength = 4
	// PendingTwinDays is how many days a booked record may lie from a pending one and still be its twin.
	PendingTwinDays = 5
)

// Group turns a ledger into events. Every live record belongs to exactly one event, the result does not depend on the order of the input, and the same ledger always gives the same events.
func Group(ledger Ledger) []Event {
	book := newBook(ledger)
	return book.eventsOf(book.foldPendingTwins(book.clusters()))
}

// BookedSuccessors maps each pending record ID to the ID of the booked record that replaced it. Pending records with no booked twin are absent.
func BookedSuccessors(ledger Ledger, pendingIDs []string) map[string]string {
	ledger.Records = slices.Clone(ledger.Records)
	for i := range ledger.Records {
		if slices.Contains(pendingIDs, ledger.Records[i].ID) {
			ledger.Records[i].Gone = false
		}
	}
	ledger.Corrections = slices.DeleteFunc(slices.Clone(ledger.Corrections), func(correction Correction) bool {
		return slices.Contains(pendingIDs, correction.RecordID) || slices.Contains(pendingIDs, correction.OtherRecordID)
	})
	book := newBook(ledger)
	clusters := book.clusters()
	successors := map[string]string{}
	for n, twin := range book.pendingTwins(clusters) {
		if twin == -1 {
			continue
		}
		if pending := book.records[clusters[n].members[0]].ID; slices.Contains(pendingIDs, pending) {
			successors[pending] = book.records[clusters[twin].members[0]].ID
		}
	}
	return successors
}

func (book *book) clusters() []cluster {
	var clusters []cluster
	for _, rule := range []func() []cluster{
		book.tiedTogether,
		book.sameBankID,
		book.returnedDebits,
		book.cardCopies,
		book.mirroredMoves,
		book.exchanges,
		book.oneSidedMoves,
		book.leftAlone,
	} {
		clusters = append(clusters, rule()...)
	}
	return clusters
}

func (book *book) tiedTogether() []cluster {
	var clusters []cluster
	for _, group := range book.tiedGroups() {
		if canTie(book.recordsOf(group)) {
			clusters = append(clusters, book.claim(book.tied(group)))
		}
	}
	return clusters
}

// TieHolds reports whether the records the user tied together with recordID can still be one event. It is true when recordID is not tied to anything.
func TieHolds(ledger Ledger, recordID string) bool {
	book := newBook(ledger)
	for _, group := range book.tiedGroups() {
		if slices.ContainsFunc(group, func(i int) bool { return book.records[i].ID == recordID }) {
			return canTie(book.recordsOf(group))
		}
	}
	return true
}

func (book *book) tiedGroups() [][]int {
	index := make(map[string]int, len(book.records))
	for i, record := range book.records {
		index[record.ID] = i
	}
	root := make([]int, len(book.records))
	for i := range root {
		root[i] = i
	}
	find := func(i int) int {
		for root[i] != i {
			i = root[i]
		}
		return i
	}
	for i, record := range book.records {
		for _, correction := range book.corrections[record.ID] {
			other, found := index[correction.OtherRecordID]
			if correction.Kind == CorrectTogether && found && !book.facts[i].apart && !book.facts[other].apart {
				a, b := find(i), find(other)
				root[max(a, b)] = min(a, b)
			}
		}
	}
	members := map[int][]int{}
	for i := range book.records {
		members[find(i)] = append(members[find(i)], i)
	}
	var groups [][]int
	for i := range book.records {
		if group := members[i]; len(group) > 1 {
			groups = append(groups, group)
		}
	}
	return groups
}

func (book *book) tied(group []int) cluster {
	debit := slices.IndexFunc(group, func(i int) bool { return book.records[i].Direction == Debit })
	credit := slices.IndexFunc(group, func(i int) bool { return book.records[i].Direction == Credit })
	switch {
	case debit == -1 || credit == -1:
		return cluster{members: book.cardFirst(group), reason: ByCorrection, move: NotAMove}
	case mirrors(book.records[group[debit]], book.records[group[credit]]):
		return cluster{members: faceFirst(group, group[debit]), reason: ByCorrection, move: book.twoSidedMoveKind(group[debit], group[credit]), counterAccount: book.records[group[credit]].AccountID}
	case !oneCurrency(book.recordsOf(group)):
		return cluster{members: []int{group[debit], group[credit]}, reason: ByCorrection, move: Exchange, counterAccount: book.records[group[credit]].AccountID}
	}
	face := group[debit]
	if book.netAmount(group) < 0 {
		face = group[credit]
	}
	return cluster{members: faceFirst(group, face), netted: true, reason: ByCorrection, move: NotAMove}
}

func canTie(records []Record) bool {
	return oneCurrency(records) || (len(records) == 2 && records[0].Direction != records[1].Direction)
}

func oneCurrency(records []Record) bool {
	return !slices.ContainsFunc(records, func(record Record) bool { return moneyOf(record).currency != moneyOf(records[0]).currency })
}

func (book *book) recordsOf(group []int) []Record {
	records := make([]Record, len(group))
	for n, i := range group {
		records[n] = book.records[i]
	}
	return records
}

func (book *book) netAmount(group []int) Amount {
	var net Amount
	for _, i := range group {
		if book.records[i].Direction == Debit {
			net += book.records[i].Amount
		} else {
			net -= book.records[i].Amount
		}
	}
	return net
}

func (book *book) sameBankID() []cluster {
	var clusters []cluster
	for _, idOf := range []func(Record) string{
		func(record Record) string { return record.EntryReference },
		func(record Record) string { return record.TransactionID },
	} {
		byID := map[string][]int{}
		var order []string
		for i, record := range book.records {
			id := idOf(record)
			if id == "" || !book.open(i) {
				continue
			}
			if byID[id] == nil {
				order = append(order, id)
			}
			byID[id] = append(byID[id], i)
		}
		for _, id := range order {
			if seen, found := book.seenTwice(byID[id]); found {
				clusters = append(clusters, book.claim(seen))
			}
		}
	}
	return clusters
}

func (book *book) seenTwice(group []int) (cluster, bool) {
	if len(group) != 2 {
		return cluster{}, false
	}
	a, b := book.records[group[0]], book.records[group[1]]
	if a.AccountID == b.AccountID || !book.sameConnection(group[0], group[1]) || !sameMoney(a, b) || daysApart(a.EffectiveDate, b.EffectiveDate) > cardMoveWindowDays {
		return cluster{}, false
	}
	if a.Direction == b.Direction {
		return cluster{members: book.cardFirst(group), reason: BySameBankID, move: NotAMove}, true
	}
	if book.refusesMove(group[0]) || book.refusesMove(group[1]) {
		return cluster{}, false
	}
	return book.twoSidedMove(group[0], group[1], BySameBankID), true
}

func (book *book) returnedDebits() []cluster {
	var clusters []cluster
	for i := range book.records {
		if !book.open(i) || !book.facts[i].meaning.DebitReturned || book.forbidsMove(book.records[i].ID) {
			continue
		}
		if payment := book.returnedPayment(i); payment != -1 {
			clusters = append(clusters, book.claim(cluster{
				members:        []int{payment, i},
				reason:         ByReturnedDebit,
				move:           ReturnedDebit,
				counterAccount: book.records[i].AccountID,
			}))
		}
	}
	return clusters
}

func (book *book) returnedPayment(i int) int {
	returned := book.records[i]
	closest, closestDays, tied := -1, 0, false
	for _, j := range book.sameMoneyAs(i) {
		payment := book.records[j]
		if !book.open(j) || book.forbidsMove(payment.ID) || payment.Direction == returned.Direction || book.facts[j].meaning.DebitReturned || !book.sameConnection(i, j) {
			continue
		}
		days := daysApart(payment.EffectiveDate, returned.EffectiveDate)
		switch {
		case days > returnedDebitDays:
		case closest == -1 || days < closestDays:
			closest, closestDays, tied = j, days, false
		case days == closestDays:
			tied = true
		}
	}
	if tied {
		return -1
	}
	return closest
}

func (book *book) sameConnection(i, j int) bool {
	a, b := book.accounts[book.records[i].AccountID], book.accounts[book.records[j].AccountID]
	return a.ID == b.ID || (a.ConnectionID != "" && a.ConnectionID == b.ConnectionID)
}

func (book *book) leftAlone() []cluster {
	var clusters []cluster
	for i := range book.records {
		if !book.claimed[i] {
			clusters = append(clusters, book.claim(cluster{members: []int{i}, move: NotAMove, doubt: book.doubts[i]}))
		}
	}
	return clusters
}

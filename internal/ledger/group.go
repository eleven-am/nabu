package ledger

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	moveWindowDays        = 3
	cardMoveWindowDays    = 7
	bookingDateDays       = 3
	reversalWindowDays    = 1
	returnedDebitDays     = 7
	repaymentWindowMonths = 12
	minTruncatedKeyLength = 4
	PendingTwinDays       = 5
)

func Group(ledger Ledger) []Event {
	book := newBook(ledger)
	return book.eventsOf(book.foldPendingTwins(book.clusters()))
}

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

type copySide uint8

const (
	notACopy copySide = iota
	cardLine
	accountLine
)

func (book *book) cardCopies() []cluster {
	var clusters []cluster
	seen := map[int]bool{}
	for card := range book.records {
		if book.copySideOf(card) == cardLine && !seen[card] {
			cards, copies := book.cardCopyComponent(card, seen)
			clusters = append(clusters, book.pairCardCopies(cards, copies)...)
		}
	}
	book.flagLinkedCopies()
	return clusters
}

func (book *book) flagLinkedCopies() {
	var cards []int
	for i := range book.records {
		if book.copySideOf(i) == cardLine {
			cards = append(cards, i)
		}
	}
	slices.SortFunc(cards, book.byPurchaseDate)
	paired := map[int]bool{}
	for _, card := range cards {
		linked := book.linkedLines(card, accountLine, book.cardPurchaseExceptPayee)
		for _, accountCopy := range linked {
			book.flagDoubt(card, PossibleDuplicate)
			book.flagDoubt(accountCopy, PossibleDuplicate)
		}
		if book.records[card].Status != Booked {
			continue
		}
		slices.SortFunc(linked, book.byPurchaseDate)
		if n := slices.IndexFunc(linked, func(i int) bool { return !paired[i] }); n != -1 {
			paired[linked[n]] = true
			book.doubtfulCopies = append(book.doubtfulCopies, cardCopy{card: book.records[card].ID, accountCopy: book.records[linked[n]].ID})
		}
	}
}

func (book *book) byPurchaseDate(a, b int) int {
	return cmp.Or(book.facts[a].purchaseDate.Compare(book.facts[b].purchaseDate), a-b)
}

func (book *book) copySideOf(i int) copySide {
	if !book.open(i) {
		return notACopy
	}
	switch book.accountType(i) {
	case CardAccount:
		return cardLine
	case CurrentAccount:
		return accountLine
	}
	return notACopy
}

func (book *book) linkedLines(i int, side copySide, joined func(card, accountCopy int) bool) []int {
	var linked []int
	for _, j := range book.sameMoneyAs(i) {
		if book.copySideOf(j) != side {
			continue
		}
		if (side == accountLine && joined(i, j)) || (side == cardLine && joined(j, i)) {
			linked = append(linked, j)
		}
	}
	return linked
}

func (book *book) cardCopyComponent(start int, seen map[int]bool) ([]int, []int) {
	var cards, copies []int
	queue := []int{start}
	seen[start] = true
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		var linked []int
		if book.copySideOf(node) == cardLine {
			cards = append(cards, node)
			linked = book.linkedLines(node, accountLine, book.sameCardPurchase)
		} else {
			copies = append(copies, node)
			linked = book.linkedLines(node, cardLine, book.sameCardPurchase)
		}
		for _, next := range linked {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return cards, copies
}

func (book *book) pairCardCopies(cards, copies []int) []cluster {
	if len(copies) == 0 {
		return nil
	}
	slices.SortFunc(cards, book.byPurchaseDate)
	slices.SortFunc(copies, book.byPurchaseDate)
	pairable := len(cards) == len(copies)
	for n := 0; pairable && n < len(cards); n++ {
		pairable = book.sameCardPurchase(cards[n], copies[n])
	}
	if !pairable {
		for _, i := range append(cards, copies...) {
			book.flagDoubt(i, PossibleDuplicate)
		}
		return nil
	}
	var clusters []cluster
	for n := range cards {
		pair := book.claim(cluster{members: []int{cards[n], copies[n]}, reason: ByCardCopy, move: NotAMove})
		if !book.refusesMove(cards[n]) && !book.refusesMove(copies[n]) && book.evidenceAllowsMove(cards[n], copies[n]) {
			book.heldCopies = append(book.heldCopies, pair)
			continue
		}
		clusters = append(clusters, pair)
	}
	return clusters
}

func (book *book) sameCardPurchase(card, accountCopy int) bool {
	return book.cardPurchaseExceptPayee(card, accountCopy) && book.samePayeeOrTruncated(card, accountCopy)
}

func (book *book) samePayeeOrTruncated(card, accountCopy int) bool {
	return book.facts[card].payee.sameOrTruncated(book.facts[accountCopy].payee)
}

func (payee payeeKeys) sameOrTruncated(other payeeKeys) bool {
	if payee.resolved != "" && payee.resolved == other.resolved {
		return true
	}
	shorter, longer := payee.clean, other.clean
	if utf8.RuneCountInString(shorter) > utf8.RuneCountInString(longer) {
		shorter, longer = longer, shorter
	}
	return utf8.RuneCountInString(shorter) >= minTruncatedKeyLength && strings.HasPrefix(longer, shorter)
}

func (book *book) cardPurchaseExceptPayee(card, accountCopy int) bool {
	a, b := book.records[card], book.records[accountCopy]
	return book.accounts[a.AccountID].ConnectionID == book.accounts[b.AccountID].ConnectionID &&
		book.facts[card].method == book.facts[accountCopy].method && a.Direction == b.Direction && sameMoney(a, b) && book.purchaseDatesAgree(card, accountCopy)
}

func (book *book) purchaseDatesAgree(a, b int) bool {
	first, second := book.facts[a], book.facts[b]
	if first.datedByBooking || second.datedByBooking {
		return daysApart(first.purchaseDate, second.purchaseDate) <= bookingDateDays
	}
	return first.purchaseDate.Equal(second.purchaseDate)
}

func (book *book) mirroredMoves() []cluster {
	var clusters []cluster
	for _, held := range book.heldCopies {
		clusters = append(clusters, book.cardCopyMove(held))
	}
	for {
		partner := make([]int, len(book.records))
		for i := range book.records {
			partner[i] = book.closestMirrorMove(i)
		}
		var round []cluster
		for i, j := range partner {
			if j > i && partner[j] == i {
				round = append(round, book.claim(book.twoSidedMove(i, j, ByMirroredMove)))
			}
		}
		if len(round) == 0 {
			break
		}
		clusters = append(clusters, round...)
	}
	book.markPossibleMoves()
	return clusters
}

func (book *book) cardCopyMove(pair cluster) cluster {
	card, accountCopy := pair.members[0], pair.members[1]
	best, bestGap, tied := -1, 0, false
	for _, j := range book.sameMoneyAs(accountCopy) {
		if !book.mirrorsCardCopy(card, accountCopy, j) {
			continue
		}
		gap := daysApart(book.records[accountCopy].EffectiveDate, book.records[j].EffectiveDate)
		switch {
		case best == -1 || gap < bestGap:
			best, bestGap, tied = j, gap, false
		case gap == bestGap:
			tied = true
		}
	}
	if best == -1 || tied {
		return pair
	}
	debit, credit := book.debitAndCredit(accountCopy, best)
	return book.claim(cluster{members: append(slices.Clone(pair.members), best), reason: ByMirroredMove, move: book.twoSidedMoveKind(debit, credit), counterAccount: book.records[credit].AccountID})
}

func (book *book) mirrorsCardCopy(card, accountCopy, j int) bool {
	partner := book.records[j]
	return book.open(j) && !book.refusesMove(j) && partner.AccountID != book.records[card].AccountID &&
		mirrors(book.records[accountCopy], partner) && daysApart(book.records[accountCopy].EffectiveDate, partner.EffectiveDate) <= moveWindowDays &&
		book.evidenceAllowsMove(card, accountCopy, j) && book.accepts(card, j) && book.accepts(accountCopy, j) && (book.accepts(j, accountCopy) || book.accepts(j, card))
}

func (book *book) closestMirrorMove(i int) int {
	best, bestGap, tied := -1, 0, false
	for _, j := range book.sameMoneyAs(i) {
		if !book.mirrorMove(i, j) {
			continue
		}
		gap := daysApart(book.records[i].EffectiveDate, book.records[j].EffectiveDate)
		switch {
		case best == -1 || gap < bestGap:
			best, bestGap, tied = j, gap, false
		case gap == bestGap:
			tied = true
		}
	}
	if tied {
		return -1
	}
	return best
}

func (book *book) markPossibleMoves() {
	for i := range book.records {
		if j := book.onlyMirror(i); j != -1 && book.onlyMirror(j) == i && book.facts[i].evidence.strength == NoEvidence && book.facts[j].evidence.strength == NoEvidence {
			book.flagDoubt(i, PossibleMove)
		}
	}
}

func (book *book) onlyMirror(i int) int {
	only := -1
	for _, j := range book.sameMoneyAs(i) {
		if !book.mirrorPair(i, j) {
			continue
		}
		if only != -1 {
			return -1
		}
		only = j
	}
	return only
}

func (book *book) mirrorMove(i, j int) bool {
	return book.mirrorPair(i, j) && book.evidenceAllowsMove(i, j) && book.accepts(i, j) && book.accepts(j, i) && book.uniqueWhenOnlyTheHolderNameSaysSo(i, j)
}

func (book *book) uniqueWhenOnlyTheHolderNameSaysSo(i, j int) bool {
	a, b := book.facts[i].evidence, book.facts[j].evidence
	restsOnHolderName := max(a.strength, b.strength) == Weak && (a.needsUniqueMirror || b.needsUniqueMirror)
	return !restsOnHolderName || (book.onlyMirror(i) == j && book.onlyMirror(j) == i)
}

func (book *book) mirrorPair(i, j int) bool {
	if i == j || !book.open(i) || !book.open(j) || book.refusesMove(i) || book.refusesMove(j) {
		return false
	}
	window := moveWindowDays
	if book.accountType(i) == CardAccount || book.accountType(j) == CardAccount {
		window = cardMoveWindowDays
	}
	return (mirrors(book.records[i], book.records[j]) || book.roundTrip(i, j)) && daysApart(book.records[i].EffectiveDate, book.records[j].EffectiveDate) <= window
}

func (book *book) accepts(i, partner int) bool {
	named := book.facts[i].evidence.otherAccount
	return named == "" || named == book.records[partner].AccountID
}

func (book *book) twoSidedMove(i, j int, reason GroupReason) cluster {
	debit, credit := book.debitAndCredit(i, j)
	return cluster{members: []int{debit, credit}, reason: reason, move: book.twoSidedMoveKind(debit, credit), counterAccount: book.records[credit].AccountID}
}

func (book *book) twoSidedMoveKind(debit, credit int) MoveKind {
	switch {
	case book.accountType(credit) == CardAccount:
		return CardBill
	case book.facts[debit].meaning.TopUp || book.facts[credit].meaning.TopUp:
		return TopUp
	}
	return Transfer
}

func (book *book) exchanges() []cluster {
	var clusters []cluster
	for i := range book.records {
		if j := book.onlyExchangePartner(i); j > i && book.onlyExchangePartner(j) == i {
			debit, credit := book.debitAndCredit(i, j)
			clusters = append(clusters, book.claim(cluster{members: []int{debit, credit}, reason: ByExchange, move: Exchange, counterAccount: book.records[credit].AccountID}))
		}
	}
	return clusters
}

func (book *book) onlyExchangePartner(i int) int {
	only := -1
	for _, j := range book.sameDayAs(i) {
		if !book.exchangeSides(i, j) {
			continue
		}
		if only != -1 {
			return -1
		}
		only = j
	}
	return only
}

func (book *book) exchangeSides(i, j int) bool {
	if i == j || !book.open(i) || !book.open(j) || book.refusesMove(i) || book.refusesMove(j) {
		return false
	}
	debit, credit := book.debitAndCredit(i, j)
	left, arrived := book.records[debit], book.records[credit]
	if left.Direction == arrived.Direction || strings.EqualFold(left.Currency, arrived.Currency) ||
		book.accounts[left.AccountID].Bank != book.accounts[arrived.AccountID].Bank || daysApart(left.EffectiveDate, arrived.EffectiveDate) != 0 {
		return false
	}
	if left.InstructedCurrency != "" || arrived.InstructedCurrency != "" {
		return instructs(left, arrived) || instructs(arrived, left)
	}
	named := book.facts[debit].meaning.ExchangeTo
	return named != "" && named == book.facts[credit].meaning.ExchangeTo && strings.EqualFold(named, arrived.Currency)
}

func instructs(a, b Record) bool {
	return a.InstructedAmount == b.Amount && strings.EqualFold(a.InstructedCurrency, b.Currency)
}

func (book *book) oneSidedMoves() []cluster {
	var clusters []cluster
	for i := range book.records {
		if !book.claimed[i] && !book.refusesMove(i) && !book.returnsToItself(i) && book.facts[i].evidence.strength >= Strong {
			clusters = append(clusters, book.claim(book.oneSidedMove(i)))
		}
	}
	return clusters
}

func (book *book) oneSidedMove(i int) cluster {
	move := cluster{members: []int{i}, reason: ByOneSidedMove, doubt: NoDoubt}
	move.counterAccount, move.counterLabel = book.otherSideOf(i)
	if move.counterAccount == "" {
		move.doubt = OtherSideUnknown
	}
	switch {
	case book.facts[i].meaning.ExchangeTo != "":
		move.move = Exchange
	case book.facts[i].meaning.TopUp:
		move.move = TopUp
	case book.records[i].Direction == Credit && book.accountType(i) == CardAccount, book.accounts[move.counterAccount].Type == CardAccount:
		move.move = CardBill
	default:
		move.move = Transfer
	}
	return move
}

func (book *book) otherSideOf(i int) (string, string) {
	record, facts := book.records[i], book.facts[i]
	if facts.evidence.otherAccount != "" {
		return facts.evidence.otherAccount, ""
	}
	switch meaning := facts.meaning; {
	case meaning.Pocket != "":
		return book.onlySiblingAccount(record, meaning.Currency, func(account Account) bool { return strings.EqualFold(account.Name, meaning.Pocket) }), meaning.Pocket
	case meaning.Currency != "":
		return book.onlySiblingAccount(record, meaning.Currency, func(account Account) bool { return account.Type == SavingsAccount }), ""
	case meaning.ExchangeTo != "":
		return book.onlySiblingAccount(record, meaning.ExchangeTo, func(account Account) bool { return account.Type != SavingsAccount }), book.accounts[record.AccountID].Bank + " " + meaning.ExchangeTo
	}
	return "", ""
}

func (book *book) onlySiblingAccount(record Record, currency string, fits func(Account) bool) string {
	bank := book.accounts[record.AccountID].Bank
	var found []string
	for _, account := range book.accountsInOrder {
		if account.ID != record.AccountID && account.Bank == bank && strings.EqualFold(account.Currency, currency) && fits(account) {
			found = append(found, account.ID)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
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

type payment struct {
	face    string
	account string
	payee   payeeKeys
	date    time.Time
	money   money
}

func (book *book) eventsOf(clusters []cluster) []Event {
	events := make([]Event, len(clusters))
	var payments []payment
	for n, c := range clusters {
		events[n] = book.eventOf(c)
		if events[n].Kind == Purchase {
			face := book.records[c.members[0]]
			payments = append(payments, payment{face: face.ID, account: face.AccountID, payee: book.facts[c.members[0]].payee, date: face.EffectiveDate, money: money{amount: events[n].Amount, currency: moneyOf(face).currency}})
		}
	}
	for n, c := range clusters {
		if events[n].Kind == "" {
			book.moneyIn(&events[n], c, payments)
		}
	}
	book.markDuplicateCopies(events)
	slices.SortFunc(events, func(a, b Event) int {
		return cmp.Or(a.Date.Compare(b.Date), strings.Compare(a.FaceRecordID, b.FaceRecordID))
	})
	return events
}

func (book *book) markDuplicateCopies(events []Event) {
	undecided := map[string]int{}
	for n, event := range events {
		if event.Doubt == PossibleDuplicate {
			undecided[event.FaceRecordID] = n
		}
	}
	for _, pair := range book.doubtfulCopies {
		_, cardUndecided := undecided[pair.card]
		if n, copyUndecided := undecided[pair.accountCopy]; cardUndecided && copyUndecided {
			events[n].DuplicateCopy = true
		}
	}
}

func (book *book) eventOf(c cluster) Event {
	face := book.records[c.members[0]]
	event := Event{
		MoveKind:         c.move,
		GroupedBy:        c.reason,
		Doubt:            c.doubt,
		Status:           Booked,
		FaceRecordID:     face.ID,
		Date:             face.EffectiveDate,
		Amount:           face.Amount,
		Currency:         face.Currency,
		Direction:        face.Direction,
		AccountID:        face.AccountID,
		CounterAccountID: c.counterAccount,
		CounterLabel:     c.counterLabel,
	}
	if !slices.ContainsFunc(c.members, func(i int) bool { return book.records[i].Status == Booked }) {
		event.Status = Pending
	}
	var descriptions []string
	for _, i := range c.members {
		record := book.records[i]
		event.RecordIDs = append(event.RecordIDs, record.ID)
		if text := strings.TrimSpace(record.Remittance); text != "" && !slices.Contains(descriptions, text) {
			descriptions = append(descriptions, text)
		}
	}
	event.Description = strings.Join(descriptions, "\n")
	if c.netted {
		net := book.netAmount(c.members)
		event.Amount, event.Direction = max(net, -net), book.records[c.members[0]].Direction
	}
	switch {
	case c.move != NotAMove:
		event.Kind = Move
		if c.move == Exchange && len(c.members) > 1 {
			arrived := book.records[c.members[1]]
			event.CounterAmount, event.CounterCurrency = arrived.Amount, arrived.Currency
		}
	case event.Direction == Debit:
		event.Kind, event.PayeeKey = Purchase, book.facts[c.members[0]].payee.resolved
		event.GroupedBy = cmp.Or(c.reason, ByOtherMoneyOut)
	default:
		event.PayeeKey = book.facts[c.members[0]].payee.resolved
	}
	return event
}

func (book *book) moneyIn(event *Event, c cluster, payments []payment) {
	face, facts := book.records[c.members[0]], book.facts[c.members[0]]
	face.Amount = event.Amount
	paid := paidPayee(payments, facts.payee, face)
	switch {
	case book.anyCorrected(c, CorrectIncome):
		event.Kind, event.GroupedBy = Income, ByCorrection
	case book.anyCorrected(c, CorrectRefund):
		event.Kind, event.GroupedBy = Refund, ByCorrection
		event.RefundOfRecordID = onlySameAmount(paid, face)
	case book.lookupRefunds[facts.payee.resolved] && facts.payee.resolved != "":
		event.Kind, event.GroupedBy = Refund, cmp.Or(c.reason, ByMoneyBack)
		event.RefundOfRecordID = onlySameAmount(paid, face)
	case facts.meaning.Reversal && len(reversedPayments(payments, facts.payee, face)) > 0:
		event.Kind, event.GroupedBy = Refund, cmp.Or(c.reason, ByMoneyBack)
		event.RefundOfRecordID = onlySameAmount(reversedPayments(payments, facts.payee, face), face)
	case len(paid) > 0 && face.Amount <= largest(paid):
		event.Kind, event.GroupedBy = Refund, cmp.Or(c.reason, ByMoneyBack)
		event.RefundOfRecordID = onlySameAmount(paid, face)
	default:
		event.Kind, event.GroupedBy = Income, cmp.Or(c.reason, ByOtherMoneyIn)
		if book.accountType(c.members[0]) == CardAccount && !everPaid(payments, facts.payee) && event.Doubt == NoDoubt {
			event.Doubt = BillOrRefund
		}
	}
}

func (book *book) anyCorrected(c cluster, kind CorrectionKind) bool {
	return slices.ContainsFunc(c.members, func(i int) bool { return book.corrected(book.records[i].ID, kind) })
}

func paidPayee(payments []payment, payee payeeKeys, credit Record) []payment {
	if payee.resolved == "" {
		return nil
	}
	earliest := credit.EffectiveDate.AddDate(0, -repaymentWindowMonths, 0)
	return slices.DeleteFunc(slices.Clone(payments), func(paid payment) bool {
		return !paid.payee.sameOrTruncated(payee) || paid.money.currency != moneyOf(credit).currency || paid.date.Before(earliest) || paid.date.After(credit.EffectiveDate)
	})
}

func reversedPayments(payments []payment, payee payeeKeys, credit Record) []payment {
	earliest := credit.EffectiveDate.AddDate(0, 0, -reversalWindowDays)
	candidates := slices.DeleteFunc(slices.Clone(payments), func(paid payment) bool {
		return paid.account != credit.AccountID || paid.money != moneyOf(credit) || paid.date.Before(earliest) || paid.date.After(credit.EffectiveDate)
	})
	samePayee := slices.DeleteFunc(slices.Clone(candidates), func(paid payment) bool { return !paid.payee.sameOrTruncated(payee) })
	if len(samePayee) > 0 {
		return samePayee
	}
	return candidates
}

func everPaid(payments []payment, payee payeeKeys) bool {
	return payee.resolved != "" && slices.ContainsFunc(payments, func(paid payment) bool { return paid.payee.sameOrTruncated(payee) })
}

func largest(payments []payment) Amount {
	var most Amount
	for _, paid := range payments {
		most = max(most, paid.money.amount)
	}
	return most
}

func onlySameAmount(payments []payment, credit Record) string {
	var found []string
	for _, paid := range payments {
		if paid.money == moneyOf(credit) {
			found = append(found, paid.face)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

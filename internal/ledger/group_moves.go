package ledger

import (
	"slices"
	"strings"
)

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

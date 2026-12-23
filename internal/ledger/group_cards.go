package ledger

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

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

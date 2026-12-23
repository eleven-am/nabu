package ledger

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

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

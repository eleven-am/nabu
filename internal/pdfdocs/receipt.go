package pdfdocs

import (
	"cmp"
	"strings"

	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	receiptEyebrow  = "Receipt"
	refundEyebrow   = "Refund"
	transferEyebrow = "Transfer between your accounts"
	pendingNote     = " The bank has not booked it yet."
)

// receiptOf lays out a transaction as a receipt document. A transfer between the
// caller's accounts, a refund and an ordinary payment each get their own heading,
// sentence and facts; a pending transaction says the bank has not booked it. It
// returns the first money-formatting error.
func receiptOf(view store.ReceiptView) (documents.Receipt, error) {
	m := newPrintContext()
	row := view.Row
	receipt := documents.Receipt{
		Generated: generatedOn(view.GeneratedOn, view.Banks),
		Eyebrow:   receiptEyebrow,
		Title:     row.Payee,
		Logo:      m.logos.of(row.Logo),
		Amount:    m.money.amount(row.Amount, row.Currency, receiptSign(row)),
	}
	switch {
	case row.BetweenAccounts():
		receipt.Eyebrow, receipt.Title = transferEyebrow, moveName(row.Move)
		receipt.Sentence = []documents.Span{{Text: "Moved from "}, {Text: cmp.Or(row.Move.From, unknownAccountName), Strong: true}, {Text: " to "}, {Text: cmp.Or(row.Move.To, unknownAccountName), Strong: true}, {Text: " on " + weekday(row.Date) + "."}}
		receipt.Facts = moveFacts(view)
	case row.Kind == store.EventRefund:
		receipt.Eyebrow = refundEyebrow
		receipt.Sentence = refundSentence(view)
		receipt.Facts = paymentFacts(m, view)
	default:
		receipt.Sentence = paymentSentence(view)
		receipt.Facts = paymentFacts(m, view)
	}
	if view.Pending {
		receipt.Sentence = append(receipt.Sentence, documents.Span{Text: pendingNote})
	}
	receipt.Facts = append(receipt.Facts, bankFacts(view)...)
	return receipt, m.money.err
}

func receiptSign(row store.DocumentRow) string {
	switch {
	case row.BetweenAccounts():
		return ""
	case row.Direction == store.DirectionCredit:
		return creditSign
	default:
		return debitSign
	}
}

func paidDay(view store.ReceiptView) string {
	if view.PaidOn.Valid {
		return weekday(view.PaidOn.Value)
	}
	return weekday(view.Row.Date)
}

func paymentSentence(view store.ReceiptView) []documents.Span {
	row := view.Row
	var sentence []documents.Span
	switch {
	case row.Direction == store.DirectionCredit:
		sentence = []documents.Span{{Text: "Received into "}, {Text: view.Account.Name, Strong: true}, {Text: " on " + paidDay(view) + "."}}
	case row.Method == ledger.CardMethod:
		sentence = []documents.Span{{Text: "Paid by card at "}, {Text: row.Payee, Strong: true}, {Text: " on " + paidDay(view) + "."}}
	case row.Method == ledger.DirectDebitMethod:
		sentence = []documents.Span{{Text: "Paid by direct debit from "}, {Text: view.Account.Name, Strong: true}, {Text: " on " + paidDay(view) + "."}}
	case row.Method == ledger.TransferMethod:
		sentence = []documents.Span{{Text: "Paid by transfer from "}, {Text: view.Account.Name, Strong: true}, {Text: " on " + paidDay(view) + "."}}
	default:
		sentence = []documents.Span{{Text: "Paid from "}, {Text: view.Account.Name, Strong: true}, {Text: " on " + paidDay(view) + "."}}
	}
	if recurring := view.Recurring; recurring != nil {
		sentence = append(sentence, documents.Span{Text: " Your " + string(recurring.Frequency) + " " + recurring.Name + " payment, tracked since " + timeOf(recurring.FirstSeen).Format(monthLayout) + "."})
	}
	return sentence
}

func refundSentence(view store.ReceiptView) []documents.Span {
	ending := "."
	if refundedInFull(view) {
		ending = ", in full."
	}
	return []documents.Span{{Text: view.Row.Payee, Strong: true}, {Text: " refunded this to your "}, {Text: view.Account.Name, Strong: true}, {Text: " on " + weekday(view.Row.Date) + ending}}
}

func refundedInFull(view store.ReceiptView) bool {
	original := view.RefundOf
	return original != nil && original.Amount.Currency == view.Row.Currency && sameAmount(original.Amount.Amount, view.Row.Amount)
}

func paymentFacts(m *printContext, view store.ReceiptView) []documents.Fact {
	row := view.Row
	facts := []documents.Fact{{Label: payeeLabel(row), Value: row.Payee}}
	switch {
	case view.PaidOn.Valid && view.BookedOn.Valid:
		facts = append(facts, documents.Fact{Label: "Paid on", Value: weekday(view.PaidOn.Value)}, documents.Fact{Label: "Booked by the bank", Value: weekday(view.BookedOn.Value)})
	case row.Direction == store.DirectionCredit:
		facts = append(facts, documents.Fact{Label: "Date", Value: weekday(row.Date)})
	}
	if view.CardLabel != "" || view.CardTail != "" {
		facts = append(facts, documents.Fact{Label: "Card", Value: joined(view.CardLabel, tailOf(view.CardTail), view.Account.Name)})
	}
	accountLabel := "From account"
	if row.Direction == store.DirectionCredit {
		accountLabel = "To account"
	}
	facts = append(facts, documents.Fact{Label: accountLabel, Value: joined(view.Account.Name, view.Account.IBAN)})
	if view.Holder != "" {
		facts = append(facts, documents.Fact{Label: "Account holder", Value: view.Holder})
	}
	if method := methodFact(view); method != "" {
		facts = append(facts, documents.Fact{Label: "Method", Value: method})
	}
	if row.Category != nil {
		hex, _ := row.Category.Color.Hex()
		facts = append(facts, documents.Fact{Label: "Category", Value: row.Category.Name, DotColor: hex})
	}
	if row.Original != nil {
		facts = append(facts, documents.Fact{Label: "Original amount", Value: m.money.figure(row.Original.Amount, row.Original.Currency, "")})
	}
	if original := view.RefundOf; original != nil {
		refund := "Your payment of " + m.money.figure(original.Amount.Amount, original.Amount.Currency, "") + " on " + weekday(original.Date)
		if refundedInFull(view) {
			refund += ", refunded in full"
		}
		facts = append(facts, documents.Fact{Label: "Refund of", Value: refund})
	}
	if len(view.RefundedBy) > 0 {
		lines := make([]string, len(view.RefundedBy))
		for i, refund := range view.RefundedBy {
			lines[i] = m.money.figure(refund.Amount.Amount, refund.Amount.Currency, "") + " on " + weekday(refund.Date)
		}
		facts = append(facts, documents.Fact{Label: "Refunded", Value: strings.Join(lines, "\n")})
	}
	return facts
}

func payeeLabel(row store.DocumentRow) string {
	switch {
	case row.Kind == store.EventRefund:
		return "Refunded by"
	case row.Direction == store.DirectionCredit:
		return "Received from"
	default:
		return "Paid to"
	}
}

func methodFact(view store.ReceiptView) string {
	switch view.Row.Method {
	case ledger.DirectDebitMethod:
		if view.Mandate == "" {
			return "SEPA direct debit"
		}
		return "SEPA direct debit · mandate " + view.Mandate
	case ledger.TransferMethod:
		return "Transfer"
	default:
		return ""
	}
}

func moveFacts(view store.ReceiptView) []documents.Fact {
	row, counter := view.Row, view.Counter
	own := joined(view.Account.Name, view.Account.IBAN)
	facts := []documents.Fact{{Label: "Date", Value: weekday(row.Date)}}
	other := ""
	if counter != nil {
		other = joined(counter.Name, counter.IBAN)
	}
	if row.Direction == store.DirectionCredit {
		facts = append(facts, documents.Fact{Label: "From", Value: cmp.Or(other, unknownAccountName)}, documents.Fact{Label: "To", Value: own})
	} else {
		facts = append(facts, documents.Fact{Label: "From", Value: own}, documents.Fact{Label: "To", Value: cmp.Or(other, unknownAccountName)})
	}
	if view.Holder != "" {
		holder := view.Holder
		if row.Move.OtherSideConnected {
			holder += ", both accounts"
		}
		facts = append(facts, documents.Fact{Label: "Account holder", Value: holder})
	}
	facts = append(facts, documents.Fact{Label: "Method", Value: "Transfer"})
	if counter != nil && counter.BookedOn.Valid {
		left, arrived := weekday(row.Date), weekday(counter.BookedOn.Value)
		if row.Direction == store.DirectionCredit {
			left, arrived = arrived, left
		}
		facts = append(facts,
			documents.Fact{Label: "Left " + cmp.Or(row.Move.From, unknownAccountName), Value: left},
			documents.Fact{Label: "Arrived at " + cmp.Or(row.Move.To, unknownAccountName), Value: arrived},
		)
	}
	return facts
}

func bankFacts(view store.ReceiptView) []documents.Fact {
	var facts []documents.Fact
	if len(view.Description) > 0 {
		facts = append(facts, documents.Fact{Label: "Bank's description", Value: strings.Join(view.Description, "\n"), Mono: true})
	}
	return append(facts, documents.Fact{Label: "Reference", Value: view.Row.EventID.String(), Mono: true})
}

func tailOf(tail string) string {
	if tail == "" {
		return ""
	}
	return "·· " + tail
}

func joined(parts ...string) string {
	return strings.Join(presentOnly(parts...), " · ")
}

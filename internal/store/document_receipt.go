package store

import (
	"cmp"
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

const receiptOperation = "receipt"

var refuseUnknownReceiptEvent = refusal{"UNKNOWN_EVENT", receiptOperation, "eventId", "the transaction does not exist"}.err

// ReceiptAccount is an account as a receipt prints it: its display name and IBAN.
type ReceiptAccount struct {
	Name string
	IBAN string
}

// ReceiptCounter is the other side of a move between accounts, with the day that
// side booked it when the account is one of the user's own.
type ReceiptCounter struct {
	ReceiptAccount
	BookedOn golem.Null[golem.Date]
}

// ReceiptRecurring is the recurring series a transaction belongs to: the series,
// its name, how often it repeats and the earliest day any of its payments was
// booked.
type ReceiptRecurring struct {
	SeriesID  golem.UUID
	Name      string
	Frequency RecurringFrequency
	FirstSeen golem.Date
}

// ReceiptRefund is a refund linked to a transaction, or the transaction a refund
// repays: its event, day and amount.
type ReceiptRefund struct {
	EventID golem.UUID
	Date    golem.Date
	Amount  DocumentMoney
}

// ReceiptView is everything the printed receipt of one transaction shows: the
// transaction row, the dates it was paid and booked, the account and its holder,
// the banks involved, card or direct debit details, the other side of a move, the
// recurring series it belongs to and the refunds linked to it. GeneratedOn is the
// viewer's current day.
type ReceiptView struct {
	Row         DocumentRow
	GeneratedOn golem.Date
	BookedOn    golem.Null[golem.Date]
	PaidOn      golem.Null[golem.Date]
	Account     ReceiptAccount
	Holder      string
	Banks       []string
	CardLabel   string
	CardTail    string
	Mandate     string
	Recurring   *ReceiptRecurring
	Description []string
	Counter     *ReceiptCounter
	RefundOf    *ReceiptRefund
	RefundedBy  []ReceiptRefund
	Pending     bool
}

// Receipt builds the receipt of one of the caller's transactions. It reads only
// what the caller owns and writes nothing. It refuses with UNKNOWN_EVENT when the
// transaction does not exist for the caller, and returns the failure of any read.
func Receipt(ctx context.Context, caller *Caller[Principal], eventID golem.UUID) (ReceiptView, error) {
	events, err := ownDocumentEvents(ctx, caller, Events.ID.Eq(eventID))
	if err != nil {
		return ReceiptView{}, err
	}
	if len(events) == 0 {
		return ReceiptView{}, refuseUnknownReceiptEvent(nil)
	}
	event := events[0]
	sources, err := documentSourcesOf(ctx, caller, events)
	if err != nil {
		return ReceiptView{}, err
	}
	receipt := ReceiptView{Description: descriptionLinesOf(event.description), Pending: event.status == RecordPending}
	if receipt.Row, err = sources.rowOf(event); err != nil {
		return ReceiptView{}, err
	}
	if receipt.GeneratedOn, err = viewerToday(ctx); err != nil {
		return ReceiptView{}, err
	}
	face := sources.faces[event.faceRecordID].record
	receipt.readMethodDetails(face, sources.ledgerAccounts[event.accountID.String()])
	if receipt.BookedOn, receipt.PaidOn, err = paymentDaysOf(ctx, caller, event.faceRecordID, face); err != nil {
		return ReceiptView{}, err
	}
	if err = receipt.readAccounts(ctx, caller, sources, event, face); err != nil {
		return ReceiptView{}, err
	}
	if receipt.Recurring, err = recurringOfReceipt(ctx, caller, event); err != nil {
		return ReceiptView{}, err
	}
	if receipt.RefundOf, receipt.RefundedBy, err = refundsOfReceipt(ctx, caller, event); err != nil {
		return ReceiptView{}, err
	}
	return receipt, nil
}

// readMethodDetails sets the card label and tail for a card payment, or the
// mandate for a direct debit, from the transaction's face record and account.
func (receipt *ReceiptView) readMethodDetails(face ledger.Record, account ledger.Account) {
	switch receipt.Row.Method {
	case ledger.CardMethod:
		receipt.CardTail = ledger.CardNumberTail(face)
		if account.Type == ledger.CardAccount {
			receipt.CardLabel = cmp.Or(ledger.CardProductOf(account.Name), account.Name)
		}
	case ledger.DirectDebitMethod:
		receipt.Mandate = ledger.MandateOf(face.Remittance)
	}
}

// paymentDaysOf returns the day the face record was booked and, when the payment
// was made on another day, the day it was paid. Both are empty when the record or
// its booking date is unknown, and the paid day is empty when it equals the
// booking day.
func paymentDaysOf(ctx context.Context, caller *Caller[Principal], faceRecordID golem.UUID, face ledger.Record) (golem.Null[golem.Date], golem.Null[golem.Date], error) {
	var none golem.Null[golem.Date]
	row, found, err := caller.Records.FindFirst(ctx, Records.Where(Records.ID.Eq(faceRecordID)), Records.Select(Records.BookingDate))
	if err != nil || !found {
		return none, none, err
	}
	booked, err := nullableValue(row, Records.BookingDate)
	if err != nil || !booked.Valid {
		return none, none, err
	}
	paid := ledger.Meaning("", ledger.BankCode{}, face.Remittance).PrintedDate
	if !face.TransactionDate.IsZero() {
		paid = face.TransactionDate
	}
	if paid.IsZero() {
		return none, none, nil
	}
	paidOn, err := golem.DateFromTime(paid)
	if err != nil || paidOn == booked.Value {
		return none, none, err
	}
	return booked, golem.Null[golem.Date]{Value: paidOn, Valid: true}, nil
}

// readAccounts sets the receipt's account, holder and banks, and for a move the
// counter side, including the day the other own account booked it.
func (receipt *ReceiptView) readAccounts(ctx context.Context, caller *Caller[Principal], sources documentSources, event documentEvent, face ledger.Record) error {
	ledgerAccount := sources.ledgerAccounts[event.accountID.String()]
	receipt.Account = ReceiptAccount{Name: sources.accounts[event.accountID].DisplayName, IBAN: ledgerAccount.IBAN}
	holder, err := accountHolderOf(ctx, caller, event.userID, ledgerAccount.Name)
	if err != nil {
		return err
	}
	receipt.Holder = holder
	receipt.Banks = []string{sources.accounts[event.accountID].Bank}
	if event.kind != EventMove {
		return nil
	}
	counter := ReceiptCounter{ReceiptAccount: ReceiptAccount{Name: receipt.Row.Move.To, IBAN: face.CounterpartyIBAN()}}
	if event.direction == DirectionCredit {
		counter.Name = receipt.Row.Move.From
	}
	if connected, known := sources.ledgerAccounts[event.counterAccountID.Value.String()]; event.counterAccountID.Valid && known {
		counter.IBAN = connected.IBAN
		if bank := sources.accounts[event.counterAccountID.Value].Bank; !slices.Contains(receipt.Banks, bank) {
			receipt.Banks = append(receipt.Banks, bank)
		}
		bookedOn, err := otherSideBookedOn(ctx, caller, event)
		if err != nil {
			return err
		}
		counter.BookedOn = bookedOn
	}
	receipt.Counter = &counter
	return nil
}

// otherSideBookedOn returns the booking day of the earliest record of the event
// on the counter account, empty when there is none.
func otherSideBookedOn(ctx context.Context, caller *Caller[Principal], event documentEvent) (golem.Null[golem.Date], error) {
	row, found, err := caller.Records.FindFirst(ctx,
		Records.Where(golem.And(Records.EventID.Eq(event.id), Records.AccountID.Eq(event.counterAccountID.Value))),
		Records.OrderBy(Records.EffectiveDate.Asc()),
		Records.Select(Records.BookingDate))
	if err != nil || !found {
		return golem.Null[golem.Date]{}, err
	}
	return nullableValue(row, Records.BookingDate)
}

// recurringOfReceipt returns the recurring series that holds the event, or nil
// when none does. FirstSeen is the earliest day of the event and the series'
// payments.
func recurringOfReceipt(ctx context.Context, caller *Caller[Principal], event documentEvent) (*ReceiptRecurring, error) {
	holding, err := SeriesHoldingEvents(ctx, caller, []golem.UUID{event.id})
	if err != nil {
		return nil, err
	}
	seriesID, held := holding[event.id]
	if !held {
		return nil, nil
	}
	rows, err := caller.RecurringSerieses.FindMany(ctx, RecurringSerieses.Where(RecurringSerieses.ID.Eq(seriesID)), RecurringSerieses.Take(1), seriesRecordFields())
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	series, err := seriesRecordOf(rows[0])
	if err != nil {
		return nil, err
	}
	payments, err := seriesPayments(ctx, caller.Events, caller.RecurringSerieses, paymentsOfSeries{
		userID: event.userID, seriesID: series.id, payeeKey: series.payeeKey, currency: series.currency,
	})
	if err != nil {
		return nil, err
	}
	names, err := LoadRecurringSeriesNames(ctx, []golem.UUID{seriesID}, RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	linked := &ReceiptRecurring{SeriesID: seriesID, Name: names[seriesID], Frequency: RecurringFrequency(series.frequency), FirstSeen: event.date}
	for _, payment := range payments {
		if compareDays(payment.charge.BookedOn, linked.FirstSeen) < 0 {
			linked.FirstSeen = payment.charge.BookedOn
		}
	}
	return linked, nil
}

// refundsOfReceipt returns the transaction the event refunds, when it refunds one
// the caller can read, and the refunds of the event ordered by day.
func refundsOfReceipt(ctx context.Context, caller *Caller[Principal], event documentEvent) (*ReceiptRefund, []ReceiptRefund, error) {
	var refundOf *ReceiptRefund
	if event.refundOf.Valid {
		originals, err := ownDocumentEvents(ctx, caller, Events.ID.Eq(event.refundOf.Value))
		if err != nil {
			return nil, nil, err
		}
		if len(originals) == 1 {
			original := receiptRefundOf(originals[0])
			refundOf = &original
		}
	}
	refunds, err := ownDocumentEvents(ctx, caller, Events.RefundOfEventID.Eq(event.id))
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(refunds, func(a, b documentEvent) int { return compareDays(a.date, b.date) })
	refundedBy := make([]ReceiptRefund, len(refunds))
	for i, refund := range refunds {
		refundedBy[i] = receiptRefundOf(refund)
	}
	return refundOf, refundedBy, nil
}

// receiptRefundOf summarises an event as a ReceiptRefund.
func receiptRefundOf(event documentEvent) ReceiptRefund {
	return ReceiptRefund{EventID: event.id, Date: event.date, Amount: DocumentMoney{Amount: event.amount, Currency: event.currency}}
}

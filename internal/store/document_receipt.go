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

type ReceiptAccount struct {
	Name string
	IBAN string
}

type ReceiptCounter struct {
	ReceiptAccount
	BookedOn golem.Null[golem.Date]
}

type ReceiptRecurring struct {
	SeriesID  golem.UUID
	Name      string
	Frequency RecurringFrequency
	FirstSeen golem.Date
}

type ReceiptRefund struct {
	EventID golem.UUID
	Date    golem.Date
	Amount  DocumentMoney
}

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

func receiptRefundOf(event documentEvent) ReceiptRefund {
	return ReceiptRefund{EventID: event.id, Date: event.date, Amount: DocumentMoney{Amount: event.amount, Currency: event.currency}}
}

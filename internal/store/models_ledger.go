package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// RecordStatus is the settlement state of a bank line, as the bank reports it.
type RecordStatus string

const (
	// RecordBooked is a line the bank has settled; only booked lines count toward totals.
	RecordBooked RecordStatus = "booked"
	// RecordPending is a line the bank has announced but not settled. It is replaced by, or retired in favour of, its booked line.
	RecordPending RecordStatus = "pending"
	// RecordCancelled is a line the bank withdrew.
	RecordCancelled RecordStatus = "cancelled"
)

// GolemEnum declares the GraphQL values of RecordStatus.
func (RecordStatus) GolemEnum() golem.EnumSpec[RecordStatus] {
	return golem.DefineEnum(
		golem.EnumValue(RecordBooked, golem.GraphQLValue("booked")),
		golem.EnumValue(RecordPending, golem.GraphQLValue("pending")),
		golem.EnumValue(RecordCancelled, golem.GraphQLValue("cancelled")),
	)
}

// Record is one line of a bank statement as the bank reported it, kept with the account. Records are never edited by the user; sync inserts them, updates them when the bank changes a line, and marks pending lines that disappear. A record is deleted when the bank re-issues the same line under a new ID, after its tab memberships and corrections are carried over to the replacement. Records are grouped into Events, which are what the user sees and totals are computed from.
//
// A record is unique per account and identity key, so fetching the same line again updates it instead of adding a copy.
type Record struct {
	_ struct{} `golem:"model;id=nabu.Record;table=records"`
	_ struct{} `golem:"unique=uq_records_account_identity(account_id,identity_key)"`
	_ struct{} `golem:"index=idx_records_account_entry_reference(account_id,entry_reference)"`
	_ struct{} `golem:"index=idx_records_account_transaction_id(account_id,transaction_id)"`
	_ struct{} `golem:"index=idx_records_user_effective_date(user_id,effective_date)"`
	_ struct{} `golem:"index=idx_records_account_status(account_id,status)"`
	_ struct{} `golem:"index=idx_records_user_event(user_id,event_id)"`

	// ID identifies this bank record.
	ID golem.UUID `db:"id" golem:"id=nabu.Record.ID;pk;default=uuid"`
	// UserID is the user who owns the account.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// AccountID is the account the line belongs to.
	AccountID golem.UUID `db:"account_id" golem:"immutable"`
	// EntryReference is the bank's entry reference for the line; empty when the bank gives none.
	EntryReference string `db:"entry_reference" golem:"type=varchar(255)"`
	// TransactionID is the bank's transaction identifier for the line; empty when the bank gives none.
	TransactionID string `db:"transaction_id" golem:"type=varchar(255)"`
	// Status is whether the line is booked, pending or cancelled.
	Status RecordStatus `db:"status"`
	// BookingDate is the day the bank booked the line; null when not reported.
	BookingDate golem.Null[golem.Date] `db:"booking_date"`
	// ValueDate is the day the money moved in value terms; null when not reported.
	ValueDate golem.Null[golem.Date] `db:"value_date"`
	// TransactionDate is the day the payment was made, as the bank reports it; null when not reported.
	TransactionDate golem.Null[golem.Date] `db:"transaction_date"`
	// Amount is the line's amount as a positive magnitude in Currency; Direction gives the sign.
	Amount golem.Decimal `db:"amount" golem:"type=decimal(18,3)"`
	// Currency is the ISO 4217 currency of Amount.
	Currency string `db:"currency" golem:"type=varchar(3)"`
	// Direction is whether the line is money in or money out.
	Direction Direction `db:"direction"`
	// BalanceAfter is the account balance the bank reports after the line; null when not reported.
	BalanceAfter golem.Null[golem.Decimal] `db:"balance_after" golem:"type=decimal(18,3)"`
	// BalanceAfterCurrency is the currency of BalanceAfter; empty when BalanceAfter is null.
	BalanceAfterCurrency string `db:"balance_after_currency" golem:"type=varchar(3)"`
	// CreditorName is the name of the party that received the money.
	CreditorName string `db:"creditor_name"`
	// DebtorName is the name of the party that paid the money.
	DebtorName string `db:"debtor_name"`
	// CreditorIBAN is the receiving party's IBAN; empty when not reported.
	CreditorIBAN string `db:"creditor_iban"`
	// DebtorIBAN is the paying party's IBAN; empty when not reported.
	DebtorIBAN string `db:"debtor_iban"`
	// CreditorAccountOther is the receiving party's non-IBAN account identifier; empty when not reported.
	CreditorAccountOther string `db:"creditor_account_other"`
	// DebtorAccountOther is the paying party's non-IBAN account identifier; empty when not reported.
	DebtorAccountOther string `db:"debtor_account_other"`
	// CreditorAgentBIC is the BIC of the receiving party's bank.
	CreditorAgentBIC string `db:"creditor_agent_bic"`
	// CreditorAgentName is the name of the receiving party's bank.
	CreditorAgentName string `db:"creditor_agent_name"`
	// DebtorAgentBIC is the BIC of the paying party's bank.
	DebtorAgentBIC string `db:"debtor_agent_bic"`
	// DebtorAgentName is the name of the paying party's bank.
	DebtorAgentName string `db:"debtor_agent_name"`
	// BankCode is the bank's own transaction code for the kind of line.
	BankCode string `db:"bank_code"`
	// BankSubCode is the finer subdivision of BankCode.
	BankSubCode string `db:"bank_sub_code"`
	// BankCodeDescription is the bank's text describing BankCode.
	BankCodeDescription string `db:"bank_code_description"`
	// MerchantCategoryCode is the four-digit card merchant category code; empty when the line is not a card payment or the bank omits it.
	MerchantCategoryCode string `db:"merchant_category_code" golem:"type=varchar(4)"`
	// ReferenceNumber is the payment reference the payer gave.
	ReferenceNumber string `db:"reference_number"`
	// ReferenceNumberSchema names the scheme ReferenceNumber follows.
	ReferenceNumberSchema string `db:"reference_number_schema"`
	// RemittanceInformation is the free text the bank shows for the line.
	RemittanceInformation string `db:"remittance_information"`
	// ExchangeRate is the rate the bank applied when the line was converted between currencies; empty otherwise.
	ExchangeRate string `db:"exchange_rate"`
	// InstructedAmount is the amount in the original currency before conversion; null when no conversion happened.
	InstructedAmount golem.Null[golem.Decimal] `db:"instructed_amount" golem:"type=decimal(18,3)"`
	// InstructedCurrency is the currency of InstructedAmount; empty when none.
	InstructedCurrency string `db:"instructed_currency" golem:"type=varchar(3)"`
	// Note is the bank's note on the line.
	Note string `db:"note"`
	// Raw is the bank's original entry as received. Sync compares it to detect lines the bank has changed. It is never exposed through the API.
	Raw string `db:"raw" golem:"internal"`
	// IdentityKey is the key that recognises the same line across fetches: derived from the bank's identifiers when it provides them, otherwise a fingerprint of the line's content. Unique per account.
	IdentityKey string `db:"identity_key" golem:"internal"`
	// EffectiveDate is the day nabu places the line on: the booking date, else the value date, else the transaction date.
	EffectiveDate golem.Date `db:"effective_date"`
	// GoneAt is when a pending line stopped being returned by the bank; null while the bank still reports it.
	GoneAt golem.Null[time.Time] `db:"gone_at"`
	// EventID is the event the line is grouped into; null until grouping has run. Deleting the event clears it.
	EventID golem.Null[golem.UUID] `db:"event_id"`
	// CreatedAt is when this bank record was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this bank record was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// Account is the account the line belongs to.
	Account *Account `db:"-" golem:"internal;relation=belongs_to;fields=account_id;references=id"`
	// Event is the event the line is grouped into.
	Event *Event `db:"-" golem:"internal;relation=belongs_to;fields=event_id;references=id"`
	// TabMembers are the tab entries that include this line.
	TabMembers []TabMember `db:"-" golem:"internal;relation=has_many;fields=id;references=record_id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, the relation that clears EventID when an event is deleted, and no GraphQL operations: records reach clients only through event queries.
func (Record) GolemModel() golem.ModelSpec[Record] {
	return golem.DefineModel(
		golem.Subscriptions[Record](
			golem.DeleteSnapshot(Records.UserID, Records.AccountID, Records.Status, Records.BookingDate, Records.ValueDate, Records.TransactionDate,
				Records.EffectiveDate, Records.Amount, Records.Currency, Records.Direction, Records.CreditorName, Records.DebtorName,
				Records.RemittanceInformation, Records.EventID),
		),
		golem.RelationOptions(Records.Event).OnDelete(golem.SetNull),
		golem.GraphQL[Record](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own records. Records are written only by sync and regrouping.
func (Record) DefinePolicy(rules *golem.Rules[Record], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Records.UserID.Eq(actor.UserID))
}

// EventKind says what an Event is for the user's finances.
type EventKind string

const (
	// EventPurchase is money spent on something; it counts toward spending.
	EventPurchase EventKind = "purchase"
	// EventIncome is money received from outside the user's accounts; it counts toward income.
	EventIncome EventKind = "income"
	// EventRefund is money returned for an earlier purchase; it reduces spending.
	EventRefund EventKind = "refund"
	// EventMove is money moved between the user's own accounts or settling a card; it counts toward neither spending nor income.
	EventMove EventKind = "move"
)

// GolemEnum declares the GraphQL values of EventKind.
func (EventKind) GolemEnum() golem.EnumSpec[EventKind] {
	return golem.DefineEnum(
		golem.EnumValue(EventPurchase, golem.GraphQLValue("purchase")),
		golem.EnumValue(EventIncome, golem.GraphQLValue("income")),
		golem.EnumValue(EventRefund, golem.GraphQLValue("refund")),
		golem.EnumValue(EventMove, golem.GraphQLValue("move")),
	)
}

// MoveKind says what sort of move an EventMove is.
type MoveKind string

const (
	// MoveNone is the value for an event that is not a move.
	MoveNone MoveKind = "none"
	// MoveTransfer is a transfer between two of the user's own accounts.
	MoveTransfer MoveKind = "transfer"
	// MoveCardBill is a payment that settles a card account's bill.
	MoveCardBill MoveKind = "cardBill"
	// MoveTopUp is money added to a prepaid or wallet account.
	MoveTopUp MoveKind = "topUp"
	// MoveExchange is a conversion between currencies.
	MoveExchange MoveKind = "exchange"
	// MoveReturnedDebit is a payment together with the line that returned it.
	MoveReturnedDebit MoveKind = "returnedDebit"
)

// GolemEnum declares the GraphQL values of MoveKind.
func (MoveKind) GolemEnum() golem.EnumSpec[MoveKind] {
	return golem.DefineEnum(
		golem.EnumValue(MoveNone, golem.GraphQLValue("none")),
		golem.EnumValue(MoveTransfer, golem.GraphQLValue("transfer")),
		golem.EnumValue(MoveCardBill, golem.GraphQLValue("cardBill")),
		golem.EnumValue(MoveTopUp, golem.GraphQLValue("topUp")),
		golem.EnumValue(MoveExchange, golem.GraphQLValue("exchange")),
		golem.EnumValue(MoveReturnedDebit, golem.GraphQLValue("returnedDebit")),
	)
}

// GroupReason says which rule grouped the records of an Event, so the user can see why lines were combined or classified as they were.
type GroupReason string

const (
	// GroupedByCorrection is the user's own correction.
	GroupedByCorrection GroupReason = "correction"
	// GroupedBySameBankID is lines the bank reported twice under the same identifier.
	GroupedBySameBankID GroupReason = "sameBankId"
	// GroupedByCardCopy is a card payment and the copy of it on the account that settles the card.
	GroupedByCardCopy GroupReason = "cardCopy"
	// GroupedByMirroredMove is an outgoing and incoming line that mirror each other between two of the user's accounts.
	GroupedByMirroredMove GroupReason = "mirroredMove"
	// GroupedByExchange is the two sides of a currency conversion.
	GroupedByExchange GroupReason = "exchange"
	// GroupedByReturnedDebit is a payment and the line that returned it.
	GroupedByReturnedDebit GroupReason = "returnedDebit"
	// GroupedByOneSidedMove is a line that reads as a move, such as a transfer, card bill, top-up or exchange, seen from one account without a matching line on the other.
	GroupedByOneSidedMove GroupReason = "oneSidedMove"
	// GroupedByMoneyBack is an incoming line classified as a refund of an earlier payment.
	GroupedByMoneyBack GroupReason = "moneyBack"
	// GroupedByOtherMoneyIn is an incoming line that is neither a move nor a refund, so it counts as income.
	GroupedByOtherMoneyIn GroupReason = "otherMoneyIn"
	// GroupedByOtherMoneyOut is an outgoing line that is not a move, so it counts as a purchase.
	GroupedByOtherMoneyOut GroupReason = "otherMoneyOut"
)

// GolemEnum declares the GraphQL values of GroupReason.
func (GroupReason) GolemEnum() golem.EnumSpec[GroupReason] {
	return golem.DefineEnum(
		golem.EnumValue(GroupedByCorrection, golem.GraphQLValue("correction")),
		golem.EnumValue(GroupedBySameBankID, golem.GraphQLValue("sameBankId")),
		golem.EnumValue(GroupedByCardCopy, golem.GraphQLValue("cardCopy")),
		golem.EnumValue(GroupedByMirroredMove, golem.GraphQLValue("mirroredMove")),
		golem.EnumValue(GroupedByExchange, golem.GraphQLValue("exchange")),
		golem.EnumValue(GroupedByReturnedDebit, golem.GraphQLValue("returnedDebit")),
		golem.EnumValue(GroupedByOneSidedMove, golem.GraphQLValue("oneSidedMove")),
		golem.EnumValue(GroupedByMoneyBack, golem.GraphQLValue("moneyBack")),
		golem.EnumValue(GroupedByOtherMoneyIn, golem.GraphQLValue("otherMoneyIn")),
		golem.EnumValue(GroupedByOtherMoneyOut, golem.GraphQLValue("otherMoneyOut")),
	)
}

// EventDoubt flags an Event whose grouping or classification nabu is unsure of, so the interface can ask the user to confirm.
type EventDoubt string

const (
	// DoubtNone means nabu is confident.
	DoubtNone EventDoubt = "none"
	// DoubtPossibleDuplicate means the event's lines may be copies of another line, such as a card payment and its copy on the settling account, that could not be paired with certainty.
	DoubtPossibleDuplicate EventDoubt = "possibleDuplicate"
	// DoubtPossibleMove means the event looks like a move between the user's accounts; it is left out of totals until the user decides.
	DoubtPossibleMove EventDoubt = "possibleMove"
	// DoubtOtherSideUnknown means the event reads as a move but the user's other account could not be identified.
	DoubtOtherSideUnknown EventDoubt = "otherSideUnknown"
	// DoubtBillOrRefund means an incoming line on a card account from a payee the user has never paid, which could be a refund or a bill payment.
	DoubtBillOrRefund EventDoubt = "billOrRefund"
)

// GolemEnum declares the GraphQL values of EventDoubt.
func (EventDoubt) GolemEnum() golem.EnumSpec[EventDoubt] {
	return golem.DefineEnum(
		golem.EnumValue(DoubtNone, golem.GraphQLValue("none")),
		golem.EnumValue(DoubtPossibleDuplicate, golem.GraphQLValue("possibleDuplicate")),
		golem.EnumValue(DoubtPossibleMove, golem.GraphQLValue("possibleMove")),
		golem.EnumValue(DoubtOtherSideUnknown, golem.GraphQLValue("otherSideUnknown")),
		golem.EnumValue(DoubtBillOrRefund, golem.GraphQLValue("billOrRefund")),
	)
}

// Event is what the user sees as one real-world occurrence: a purchase, a payment received, a refund or a move between accounts. It groups one or more Records, for example a card payment and its copy on the settling account, and it holds the classification and the figures that totals and charts are computed from.
//
// Events are derived data. Regrouping builds them from records and user decisions. Category assignments also project their saved choice onto affected events in the same transaction.
type Event struct {
	_ struct{} `golem:"model;id=nabu.Event;table=events"`
	_ struct{} `golem:"index=idx_events_user_date(user_id,date)"`
	_ struct{} `golem:"index=idx_events_user_payee(user_id,payee_key)"`
	_ struct{} `golem:"index=idx_events_face_record(face_record_id)"`

	// ID identifies this ledger event.
	ID golem.UUID `db:"id" golem:"id=nabu.Event.ID;pk;default=uuid"`
	// UserID is the user who owns the event.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// Kind is whether the event is a purchase, income, refund or move.
	Kind EventKind `db:"kind"`
	// MoveKind is the sort of move; MoveNone unless Kind is EventMove.
	MoveKind MoveKind `db:"move_kind"`
	// Date is the day the event is placed on, taken from its face record.
	Date golem.Date `db:"date"`
	// Week is the Monday of Date's week, kept for grouping in analytics.
	Week golem.Date `db:"week"`
	// Month is the first day of Date's month, kept for grouping in analytics.
	Month golem.Date `db:"month"`
	// Amount is the event's amount as a positive magnitude in Currency.
	Amount golem.Decimal `db:"amount" golem:"type=decimal(18,3)"`
	// Currency is the ISO 4217 currency of Amount.
	Currency string `db:"currency" golem:"type=varchar(3)"`
	// Direction is whether the face record is money in or money out.
	Direction Direction `db:"direction"`
	// AccountID is the account of the face record.
	AccountID golem.UUID `db:"account_id"`
	// FaceRecordID is the record that represents the event: its date, amount and account are the event's own.
	FaceRecordID golem.UUID `db:"face_record_id"`
	// CounterAccountID is the user's other account on a move; null otherwise or when the other side is unknown.
	CounterAccountID golem.Null[golem.UUID] `db:"counter_account_id"`
	// CounterLabel is the text naming the other side of a move, such as the account or party name; empty when there is none.
	CounterLabel string `db:"counter_label"`
	// CounterAmount is the amount received on the other side of a currency conversion; null otherwise.
	CounterAmount golem.Null[golem.Decimal] `db:"counter_amount" golem:"type=decimal(18,3)"`
	// CounterCurrency is the currency of CounterAmount; null otherwise.
	CounterCurrency golem.Null[string] `db:"counter_currency" golem:"type=varchar(3)"`
	// PayeeKey is the normalised identity of the other party, shared by every event with the same payee and used to look up payee rules and identities; empty when there is no payee.
	PayeeKey string `db:"payee_key" golem:"type=varchar(255)"`
	// RefundOfEventID is the purchase a refund returns; null when the refund could not be matched or the event is not a refund.
	RefundOfEventID golem.Null[golem.UUID] `db:"refund_of_event_id"`
	// CategoryID is the event's category; null when uncategorised. Deleting the category clears it.
	CategoryID golem.Null[golem.UUID] `db:"category_id"`
	// CategoryReason is why the event has its category, or why it has none.
	CategoryReason CategoryReason `db:"category_reason"`
	// GroupedBy is the rule that grouped the event's records.
	GroupedBy GroupReason `db:"grouped_by"`
	// Doubt is what nabu is unsure about, if anything.
	Doubt EventDoubt `db:"doubt"`
	// Status is the settlement state of the face record.
	Status RecordStatus `db:"status"`
	// Description is the wording of the event's records, one per line.
	Description string `db:"description"`
	// Counted is whether the event contributes to spending or income totals: booked, not a move, not doubtful as a move, and not a withheld duplicate.
	Counted bool `db:"counted"`
	// Spend is the event's contribution to spending in Currency: positive for a purchase, negative for a refund, zero when not counted.
	Spend golem.Decimal `db:"spend" golem:"type=decimal(18,3)"`
	// Received is the event's contribution to income in Currency: the amount for income, zero otherwise or when not counted.
	Received golem.Decimal `db:"received" golem:"type=decimal(18,3)"`
	// Category is the event's category.
	Category *Category `db:"-" golem:"relation=belongs_to;fields=category_id;references=id"`
	// Records are the lines grouped into the event.
	Records []Record `db:"-" golem:"relation=has_many;fields=id;references=event_id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, the relation that clears CategoryID when a category is deleted, and the aggregate and group-by GraphQL operations with their analytics dimensions, measures and row limits.
func (Event) GolemModel() golem.ModelSpec[Event] {
	return golem.DefineModel(
		golem.Subscriptions[Event](
			golem.DeleteSnapshot(Events.UserID, Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction,
				Events.AccountID, Events.FaceRecordID, Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency,
				Events.PayeeKey, Events.RefundOfEventID, Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status,
				Events.Description, Events.Counted, Events.Spend, Events.Received),
		),
		golem.RelationOptions(Events.Category).OnDelete(golem.SetNull),
		golem.Analytics[Event](
			golem.AnalyticsDimensions(Events.Date, Events.Week, Events.Month, Events.Kind, Events.Direction, Events.Currency, Events.CategoryID),
			golem.AnalyticsMeasures(Events.ID, Events.Amount, Events.Date, Events.Spend, Events.Received),
			golem.AnalyticsLimits[Event](500, 10_000),
		),
		golem.GraphQL[Event](golem.GraphQLOperations(golem.GraphQLAggregate, golem.GraphQLGroupBy)),
	)
}

// DefinePolicy lets users read their own events and project a saved category through AssignCategory.
func (Event) DefinePolicy(rules *golem.Rules[Event], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Events.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, AssignCategory).CanUpdateFields(own, Events.CategoryID, Events.CategoryReason)
		golem.Within(rules, MCPAssignCategory).CanUpdateFields(own, Events.CategoryID, Events.CategoryReason)
	}
}

package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type RecordStatus string

const (
	RecordBooked    RecordStatus = "booked"
	RecordPending   RecordStatus = "pending"
	RecordCancelled RecordStatus = "cancelled"
)

func (RecordStatus) GolemEnum() golem.EnumSpec[RecordStatus] {
	return golem.DefineEnum(
		golem.EnumValue(RecordBooked, golem.GraphQLValue("booked")),
		golem.EnumValue(RecordPending, golem.GraphQLValue("pending")),
		golem.EnumValue(RecordCancelled, golem.GraphQLValue("cancelled")),
	)
}

type Record struct {
	_ struct{} `golem:"model;id=nabu.Record;table=records"`
	_ struct{} `golem:"unique=uq_records_account_identity(account_id,identity_key)"`
	_ struct{} `golem:"index=idx_records_account_entry_reference(account_id,entry_reference)"`
	_ struct{} `golem:"index=idx_records_account_transaction_id(account_id,transaction_id)"`
	_ struct{} `golem:"index=idx_records_user_effective_date(user_id,effective_date)"`
	_ struct{} `golem:"index=idx_records_account_status(account_id,status)"`
	_ struct{} `golem:"index=idx_records_user_event(user_id,event_id)"`

	ID                    golem.UUID                `db:"id" golem:"id=nabu.Record.ID;pk;default=uuid"`
	UserID                golem.UUID                `db:"user_id" golem:"internal;immutable"`
	AccountID             golem.UUID                `db:"account_id" golem:"immutable"`
	EntryReference        string                    `db:"entry_reference" golem:"type=varchar(255)"`
	TransactionID         string                    `db:"transaction_id" golem:"type=varchar(255)"`
	Status                RecordStatus              `db:"status"`
	BookingDate           golem.Null[golem.Date]    `db:"booking_date"`
	ValueDate             golem.Null[golem.Date]    `db:"value_date"`
	TransactionDate       golem.Null[golem.Date]    `db:"transaction_date"`
	Amount                golem.Decimal             `db:"amount" golem:"type=decimal(18,3)"`
	Currency              string                    `db:"currency" golem:"type=varchar(3)"`
	Direction             Direction                 `db:"direction"`
	BalanceAfter          golem.Null[golem.Decimal] `db:"balance_after" golem:"type=decimal(18,3)"`
	BalanceAfterCurrency  string                    `db:"balance_after_currency" golem:"type=varchar(3)"`
	CreditorName          string                    `db:"creditor_name"`
	DebtorName            string                    `db:"debtor_name"`
	CreditorIBAN          string                    `db:"creditor_iban"`
	DebtorIBAN            string                    `db:"debtor_iban"`
	CreditorAccountOther  string                    `db:"creditor_account_other"`
	DebtorAccountOther    string                    `db:"debtor_account_other"`
	CreditorAgentBIC      string                    `db:"creditor_agent_bic"`
	CreditorAgentName     string                    `db:"creditor_agent_name"`
	DebtorAgentBIC        string                    `db:"debtor_agent_bic"`
	DebtorAgentName       string                    `db:"debtor_agent_name"`
	BankCode              string                    `db:"bank_code"`
	BankSubCode           string                    `db:"bank_sub_code"`
	BankCodeDescription   string                    `db:"bank_code_description"`
	MerchantCategoryCode  string                    `db:"merchant_category_code" golem:"type=varchar(4)"`
	ReferenceNumber       string                    `db:"reference_number"`
	ReferenceNumberSchema string                    `db:"reference_number_schema"`
	RemittanceInformation string                    `db:"remittance_information"`
	ExchangeRate          string                    `db:"exchange_rate"`
	InstructedAmount      golem.Null[golem.Decimal] `db:"instructed_amount" golem:"type=decimal(18,3)"`
	InstructedCurrency    string                    `db:"instructed_currency" golem:"type=varchar(3)"`
	Note                  string                    `db:"note"`
	Raw                   string                    `db:"raw" golem:"internal"`
	IdentityKey           string                    `db:"identity_key" golem:"internal"`
	EffectiveDate         golem.Date                `db:"effective_date"`
	GoneAt                golem.Null[time.Time]     `db:"gone_at"`
	EventID               golem.Null[golem.UUID]    `db:"event_id"`
	CreatedAt             time.Time                 `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt             time.Time                 `db:"updated_at" golem:"updated;readonly"`
	Account               *Account                  `db:"-" golem:"internal;relation=belongs_to;fields=account_id;references=id"`
	Event                 *Event                    `db:"-" golem:"internal;relation=belongs_to;fields=event_id;references=id"`
	TabMembers            []TabMember               `db:"-" golem:"internal;relation=has_many;fields=id;references=record_id"`
}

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

func (Record) DefinePolicy(rules *golem.Rules[Record], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Records.UserID.Eq(actor.UserID))
}

type EventKind string

const (
	EventPurchase EventKind = "purchase"
	EventIncome   EventKind = "income"
	EventRefund   EventKind = "refund"
	EventMove     EventKind = "move"
)

func (EventKind) GolemEnum() golem.EnumSpec[EventKind] {
	return golem.DefineEnum(
		golem.EnumValue(EventPurchase, golem.GraphQLValue("purchase")),
		golem.EnumValue(EventIncome, golem.GraphQLValue("income")),
		golem.EnumValue(EventRefund, golem.GraphQLValue("refund")),
		golem.EnumValue(EventMove, golem.GraphQLValue("move")),
	)
}

type MoveKind string

const (
	MoveNone          MoveKind = "none"
	MoveTransfer      MoveKind = "transfer"
	MoveCardBill      MoveKind = "cardBill"
	MoveTopUp         MoveKind = "topUp"
	MoveExchange      MoveKind = "exchange"
	MoveReturnedDebit MoveKind = "returnedDebit"
)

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

type GroupReason string

const (
	GroupedByCorrection    GroupReason = "correction"
	GroupedBySameBankID    GroupReason = "sameBankId"
	GroupedByCardCopy      GroupReason = "cardCopy"
	GroupedByMirroredMove  GroupReason = "mirroredMove"
	GroupedByExchange      GroupReason = "exchange"
	GroupedByReturnedDebit GroupReason = "returnedDebit"
	GroupedByOneSidedMove  GroupReason = "oneSidedMove"
	GroupedByMoneyBack     GroupReason = "moneyBack"
	GroupedByOtherMoneyIn  GroupReason = "otherMoneyIn"
	GroupedByOtherMoneyOut GroupReason = "otherMoneyOut"
)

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

type EventDoubt string

const (
	DoubtNone              EventDoubt = "none"
	DoubtPossibleDuplicate EventDoubt = "possibleDuplicate"
	DoubtPossibleMove      EventDoubt = "possibleMove"
	DoubtOtherSideUnknown  EventDoubt = "otherSideUnknown"
	DoubtBillOrRefund      EventDoubt = "billOrRefund"
)

func (EventDoubt) GolemEnum() golem.EnumSpec[EventDoubt] {
	return golem.DefineEnum(
		golem.EnumValue(DoubtNone, golem.GraphQLValue("none")),
		golem.EnumValue(DoubtPossibleDuplicate, golem.GraphQLValue("possibleDuplicate")),
		golem.EnumValue(DoubtPossibleMove, golem.GraphQLValue("possibleMove")),
		golem.EnumValue(DoubtOtherSideUnknown, golem.GraphQLValue("otherSideUnknown")),
		golem.EnumValue(DoubtBillOrRefund, golem.GraphQLValue("billOrRefund")),
	)
}

type Event struct {
	_ struct{} `golem:"model;id=nabu.Event;table=events"`
	_ struct{} `golem:"index=idx_events_user_date(user_id,date)"`
	_ struct{} `golem:"index=idx_events_user_payee(user_id,payee_key)"`
	_ struct{} `golem:"index=idx_events_face_record(face_record_id)"`

	ID               golem.UUID                `db:"id" golem:"id=nabu.Event.ID;pk;default=uuid"`
	UserID           golem.UUID                `db:"user_id" golem:"internal;immutable"`
	Kind             EventKind                 `db:"kind"`
	MoveKind         MoveKind                  `db:"move_kind"`
	Date             golem.Date                `db:"date"`
	Week             golem.Date                `db:"week"`
	Month            golem.Date                `db:"month"`
	Amount           golem.Decimal             `db:"amount" golem:"type=decimal(18,3)"`
	Currency         string                    `db:"currency" golem:"type=varchar(3)"`
	Direction        Direction                 `db:"direction"`
	AccountID        golem.UUID                `db:"account_id"`
	FaceRecordID     golem.UUID                `db:"face_record_id"`
	CounterAccountID golem.Null[golem.UUID]    `db:"counter_account_id"`
	CounterLabel     string                    `db:"counter_label"`
	CounterAmount    golem.Null[golem.Decimal] `db:"counter_amount" golem:"type=decimal(18,3)"`
	CounterCurrency  golem.Null[string]        `db:"counter_currency" golem:"type=varchar(3)"`
	PayeeKey         string                    `db:"payee_key" golem:"type=varchar(255)"`
	RefundOfEventID  golem.Null[golem.UUID]    `db:"refund_of_event_id"`
	CategoryID       golem.Null[golem.UUID]    `db:"category_id"`
	CategoryReason   CategoryReason            `db:"category_reason"`
	GroupedBy        GroupReason               `db:"grouped_by"`
	Doubt            EventDoubt                `db:"doubt"`
	Status           RecordStatus              `db:"status"`
	Description      string                    `db:"description"`
	Counted          bool                      `db:"counted"`
	Spend            golem.Decimal             `db:"spend" golem:"type=decimal(18,3)"`
	Received         golem.Decimal             `db:"received" golem:"type=decimal(18,3)"`
	Category         *Category                 `db:"-" golem:"relation=belongs_to;fields=category_id;references=id"`
	Records          []Record                  `db:"-" golem:"relation=has_many;fields=id;references=event_id"`
}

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

func (Event) DefinePolicy(rules *golem.Rules[Event], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Events.UserID.Eq(actor.UserID))
}

type CorrectionKind string

const (
	CorrectionTogether CorrectionKind = "together"
	CorrectionApart    CorrectionKind = "apart"
	CorrectionMove     CorrectionKind = "move"
	CorrectionNotMove  CorrectionKind = "notMove"
	CorrectionRefund   CorrectionKind = "refund"
	CorrectionIncome   CorrectionKind = "income"
	CorrectionCategory CorrectionKind = "category"
)

func (CorrectionKind) GolemEnum() golem.EnumSpec[CorrectionKind] {
	return golem.DefineEnum(
		golem.EnumValue(CorrectionTogether, golem.GraphQLValue("together")),
		golem.EnumValue(CorrectionApart, golem.GraphQLValue("apart")),
		golem.EnumValue(CorrectionMove, golem.GraphQLValue("move")),
		golem.EnumValue(CorrectionNotMove, golem.GraphQLValue("notMove")),
		golem.EnumValue(CorrectionRefund, golem.GraphQLValue("refund")),
		golem.EnumValue(CorrectionIncome, golem.GraphQLValue("income")),
		golem.EnumValue(CorrectionCategory, golem.GraphQLValue("category")),
	)
}

type Correction struct {
	_ struct{} `golem:"model;id=nabu.Correction;table=corrections"`
	_ struct{} `golem:"index=idx_corrections_user_record(user_id,record_id)"`

	ID            golem.UUID             `db:"id" golem:"id=nabu.Correction.ID;pk;default=uuid"`
	UserID        golem.UUID             `db:"user_id" golem:"internal;immutable"`
	RecordID      golem.UUID             `db:"record_id" golem:"immutable"`
	Kind          CorrectionKind         `db:"kind" golem:"immutable"`
	OtherRecordID golem.Null[golem.UUID] `db:"other_record_id" golem:"immutable"`
	AccountID     golem.Null[golem.UUID] `db:"account_id" golem:"immutable"`
	CategoryID    golem.Null[golem.UUID] `db:"category_id" golem:"immutable"`
	CreatedAt     time.Time              `db:"created_at" golem:"default=now;readonly"`
	Category      *Category              `db:"-" golem:"internal;relation=belongs_to;fields=category_id;references=id"`
}

func (Correction) GolemModel() golem.ModelSpec[Correction] {
	return golem.DefineModel(
		golem.RelationOptions(Corrections.Category).OnDelete(golem.Cascade),
		golem.GraphQL[Correction](golem.GraphQLOperations()),
	)
}

func (Correction) DefinePolicy(rules *golem.Rules[Correction], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Corrections.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, MergeRecords).CanCreate(own)
		golem.Within(rules, MergeRecords).CanDelete(own)
		golem.Within(rules, SplitRecord).CanCreate(own)
		golem.Within(rules, SplitRecord).CanDelete(own)
		golem.Within(rules, MarkMove).CanCreate(own)
		golem.Within(rules, MarkMove).CanDelete(own)
		golem.Within(rules, MarkNotMove).CanCreate(own)
		golem.Within(rules, MarkNotMove).CanDelete(own)
		golem.Within(rules, MarkRefund).CanCreate(own)
		golem.Within(rules, MarkRefund).CanDelete(own)
		golem.Within(rules, MarkIncome).CanCreate(own)
		golem.Within(rules, MarkIncome).CanDelete(own)
		golem.Within(rules, AssignCategory).CanCreate(own)
		golem.Within(rules, AssignCategory).CanDelete(own)
		golem.Within(rules, ResetCategory).CanDelete(own)
	}
}

type AliasSource string

const (
	AliasNone    AliasSource = "none"
	AliasWebsite AliasSource = "website"
	AliasUser    AliasSource = "user"
)

func (AliasSource) GolemEnum() golem.EnumSpec[AliasSource] {
	return golem.DefineEnum(
		golem.EnumValue(AliasNone, golem.GraphQLValue("none")),
		golem.EnumValue(AliasWebsite, golem.GraphQLValue("website")),
		golem.EnumValue(AliasUser, golem.GraphQLValue("user")),
	)
}

type PayeeRule struct {
	_ struct{} `golem:"model;id=nabu.PayeeRule;table=payee_rules"`
	_ struct{} `golem:"unique=uq_payee_rules_user_payee(user_id,payee_key)"`
	_ struct{} `golem:"index=idx_payee_rules_account(account_id)"`

	ID           golem.UUID             `db:"id" golem:"id=nabu.PayeeRule.ID;pk;default=uuid"`
	UserID       golem.UUID             `db:"user_id" golem:"internal;immutable"`
	PayeeKey     string                 `db:"payee_key" golem:"immutable;type=varchar(255)"`
	CategoryID   golem.Null[golem.UUID] `db:"category_id"`
	SameAs       golem.Null[string]     `db:"same_as" golem:"type=varchar(255)"`
	SameAsSource AliasSource            `db:"same_as_source" golem:"default=none"`
	OwnAccount   bool                   `db:"own_account" golem:"default=false"`
	AccountID    golem.Null[golem.UUID] `db:"account_id"`
	Category     *Category              `db:"-" golem:"internal;relation=belongs_to;fields=category_id;references=id"`
	Account      *Account               `db:"-" golem:"internal;relation=belongs_to;fields=account_id;references=id"`
}

func (PayeeRule) GolemModel() golem.ModelSpec[PayeeRule] {
	return golem.DefineModel(
		golem.Subscriptions[PayeeRule](
			golem.DeleteSnapshot(PayeeRules.UserID, PayeeRules.PayeeKey, PayeeRules.CategoryID, PayeeRules.SameAs, PayeeRules.SameAsSource),
		),
		golem.RelationOptions(PayeeRules.Category).OnDelete(golem.SetNull),
		golem.RelationOptions(PayeeRules.Account).OnDelete(golem.SetNull),
		golem.GraphQL[PayeeRule](golem.GraphQLOperations(golem.GraphQLFindMany)),
	)
}

func (PayeeRule) DefinePolicy(rules *golem.Rules[PayeeRule], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := PayeeRules.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, MarkMove).CanCreate(own)
		golem.Within(rules, MarkMove).CanUpdate(own)
		golem.Within(rules, AssignCategory).CanCreate(own)
		golem.Within(rules, AssignCategory).CanUpdate(own)
		golem.Within(rules, AssignCategoryToPayees).CanCreate(own)
		golem.Within(rules, AssignCategoryToPayees).CanUpdate(own)
		golem.Within(rules, AssignCategoryToSimilarPayees).CanCreate(own)
		golem.Within(rules, AssignCategoryToSimilarPayees).CanUpdate(own)
		golem.Within(rules, ResetCategory).CanUpdate(own)
		golem.Within(rules, SamePayee).CanCreate(own)
		golem.Within(rules, SamePayee).CanUpdate(own)
		golem.Within(rules, NotSamePayee).CanCreate(own)
		golem.Within(rules, NotSamePayee).CanUpdate(own)
	}
}

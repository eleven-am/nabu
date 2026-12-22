package ledger

import "time"

type EventKind string

const (
	Purchase EventKind = "purchase"
	Income   EventKind = "income"
	Refund   EventKind = "refund"
	Move     EventKind = "move"
)

type MoveKind string

const (
	NotAMove      MoveKind = "none"
	Transfer      MoveKind = "transfer"
	CardBill      MoveKind = "cardBill"
	TopUp         MoveKind = "topUp"
	Exchange      MoveKind = "exchange"
	ReturnedDebit MoveKind = "returnedDebit"
)

type GroupReason string

const (
	ByCorrection    GroupReason = "correction"
	BySameBankID    GroupReason = "sameBankId"
	ByCardCopy      GroupReason = "cardCopy"
	ByMirroredMove  GroupReason = "mirroredMove"
	ByExchange      GroupReason = "exchange"
	ByReturnedDebit GroupReason = "returnedDebit"
	ByOneSidedMove  GroupReason = "oneSidedMove"
	ByMoneyBack     GroupReason = "moneyBack"
	ByOtherMoneyIn  GroupReason = "otherMoneyIn"
	ByOtherMoneyOut GroupReason = "otherMoneyOut"
)

type EventDoubt string

const (
	NoDoubt           EventDoubt = "none"
	PossibleDuplicate EventDoubt = "possibleDuplicate"
	PossibleMove      EventDoubt = "possibleMove"
	OtherSideUnknown  EventDoubt = "otherSideUnknown"
	BillOrRefund      EventDoubt = "billOrRefund"
)

type Event struct {
	Kind             EventKind
	MoveKind         MoveKind
	GroupedBy        GroupReason
	Doubt            EventDoubt
	DuplicateCopy    bool
	Status           RecordStatus
	FaceRecordID     string
	RecordIDs        []string
	Date             time.Time
	Amount           Amount
	Currency         string
	Direction        Direction
	AccountID        string
	CounterAccountID string
	CounterLabel     string
	CounterAmount    Amount
	CounterCurrency  string
	PayeeKey         string
	RefundOfRecordID string
	Description      string
}

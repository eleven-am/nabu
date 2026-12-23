package ledger

import "time"

// EventKind says what an Event is for the user's money.
type EventKind string

const (
	// Purchase is money spent.
	Purchase EventKind = "purchase"
	// Income is money received that is not a refund or a move.
	Income EventKind = "income"
	// Refund is money received back. It comes from the user's refund correction, from a payee on the lookup-refund list, from a reversal of a payment on the same account, or from a credit from a payee paid earlier.
	Refund EventKind = "refund"
	// Move is money passing between the user's own accounts.
	Move EventKind = "move"
)

// MoveKind says which kind of own-account move an Event is.
type MoveKind string

const (
	// NotAMove marks an Event that is not a move.
	NotAMove MoveKind = "none"
	// Transfer is a transfer between two own accounts.
	Transfer MoveKind = "transfer"
	// CardBill is a card account settled from another account.
	CardBill MoveKind = "cardBill"
	// TopUp is a move whose bank wording says it tops up an account.
	TopUp MoveKind = "topUp"
	// Exchange is a currency exchange between two own accounts.
	Exchange MoveKind = "exchange"
	// ReturnedDebit is a debit that was returned by the bank.
	ReturnedDebit MoveKind = "returnedDebit"
)

// GroupReason names the rule that put an Event's records together.
type GroupReason string

const (
	// ByCorrection means a user correction decided the grouping or, when only the income or refund kind was corrected, the kind.
	ByCorrection GroupReason = "correction"
	// BySameBankID means the bank gave the records one identifier.
	BySameBankID GroupReason = "sameBankId"
	// ByCardCopy means a card line and its copy on the account were paired.
	ByCardCopy GroupReason = "cardCopy"
	// ByMirroredMove means a debit and a credit on two own accounts mirror each other.
	ByMirroredMove GroupReason = "mirroredMove"
	// ByExchange means the two sides of a currency exchange were paired.
	ByExchange GroupReason = "exchange"
	// ByReturnedDebit means a debit was paired with its return.
	ByReturnedDebit GroupReason = "returnedDebit"
	// ByOneSidedMove means one record is a move whose other side is not in the ledger.
	ByOneSidedMove GroupReason = "oneSidedMove"
	// ByMoneyBack means a credit was classed as a refund because it matches an earlier payment to the same payee, a reversed payment on the same account, or a payee on the lookup-refund list.
	ByMoneyBack GroupReason = "moneyBack"
	// ByOtherMoneyIn means a credit matched no other rule.
	ByOtherMoneyIn GroupReason = "otherMoneyIn"
	// ByOtherMoneyOut means a debit matched no other rule.
	ByOtherMoneyOut GroupReason = "otherMoneyOut"
)

// EventDoubt records a reason the grouping of an Event may be wrong.
type EventDoubt string

const (
	// NoDoubt means the grouping is confident.
	NoDoubt EventDoubt = "none"
	// PossibleDuplicate means the record may be a copy of another line that could not be paired for certain.
	PossibleDuplicate EventDoubt = "possibleDuplicate"
	// PossibleMove means the record may be a move that lacks enough evidence.
	PossibleMove EventDoubt = "possibleMove"
	// OtherSideUnknown means the record is a move whose other account could not be named.
	OtherSideUnknown EventDoubt = "otherSideUnknown"
	// BillOrRefund means a card credit may be either a bill payment or a refund.
	BillOrRefund EventDoubt = "billOrRefund"
)

// Event is one real-world money event made of one or more records. FaceRecordID names the record that represents it; RecordIDs lists all of them.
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

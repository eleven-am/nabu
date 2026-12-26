package categories

import "github.com/eleven-am/nabu/internal/ledger"

// Choice is a category a person picked. Made is true when a choice exists; Category is
// then the chosen category's ID, which is the zero value when the person chose no
// category.
type Choice[ID comparable] struct {
	Made     bool
	Category ID
}

// Evidence is everything Decide considers about one event: its kind, the person's
// choices for the payment and for its payee, the Decision of the purchase a refund
// returns, and the payment's own EventEvidence. ID identifies a person's category.
type Evidence[ID comparable] struct {
	Kind          ledger.EventKind
	PaymentChoice Choice[ID]
	PayeeChoice   Choice[ID]
	Refunded      Decision[ID]
	Payment       EventEvidence
}

// Decision is the outcome of Decide. Reason says which rule applied. Chosen holds the
// person's category ID when they picked it; Key holds the built-in category key when a
// rule assigned it; both are empty for ReasonNone.
type Decision[ID comparable] struct {
	Reason Reason
	Chosen ID
	Key    string
}

// ByUser reports whether the person chose the category, for the payment or its payee.
func (decision Decision[ID]) ByUser() bool {
	return decision.Reason == ReasonManual || decision.Reason == ReasonMerchantHistory
}

// Undecided returns the Decision of an event that no rule categorised.
func Undecided[ID comparable]() Decision[ID] {
	return Decision[ID]{Reason: ReasonNone}
}

// DecideUserChoice applies the rules that can settle an event without automatic
// evidence. The second result reports whether the category is settled, including
// when an own-account move or an explicit choice leaves the event uncategorised.
func DecideUserChoice[ID comparable](kind ledger.EventKind, payment, payee Choice[ID]) (Decision[ID], bool) {
	switch {
	case kind == ledger.Move:
		return Undecided[ID](), true
	case payment.Made:
		return Decision[ID]{Reason: ReasonManual, Chosen: payment.Category}, true
	case payee.Made:
		return Decision[ID]{Reason: ReasonMerchantHistory, Chosen: payee.Category}, true
	default:
		return Decision[ID]{}, false
	}
}

// Decide returns the category of an event by the first rule that applies: moves
// between a person's own accounts are never categorised; then the person's choice for
// the payment, their category for the payee, a refund's purchase's decision, income,
// and finally the payment's signals: the bank's wording (loan, fee or cash), the card
// merchant code, the lookup's category, the lookup's card code, and a transfer to a
// person. It returns Undecided when no rule applies.
func Decide[ID comparable](evidence Evidence[ID]) Decision[ID] {
	if decided, settled := DecideUserChoice(evidence.Kind, evidence.PaymentChoice, evidence.PayeeChoice); settled {
		return decided
	}
	switch {
	case evidence.Kind == ledger.Refund:
		return evidence.Refunded
	case evidence.Kind == ledger.Income:
		return Decision[ID]{Reason: ReasonIncome, Key: IncomeKey}
	}
	if match, matched := purchaseCategory(evidence.Payment); matched {
		return Decision[ID]{Reason: match.Reason, Key: match.Key}
	}
	return Undecided[ID]()
}

package categories

import "github.com/eleven-am/nabu/internal/ledger"

type Choice[ID comparable] struct {
	Made     bool
	Category ID
}

type Evidence[ID comparable] struct {
	Kind          ledger.EventKind
	PaymentChoice Choice[ID]
	PayeeChoice   Choice[ID]
	Refunded      Decision[ID]
	Payment       EventEvidence
}

type Decision[ID comparable] struct {
	Reason Reason
	Chosen ID
	Key    string
}

func (decision Decision[ID]) ByUser() bool {
	return decision.Reason == ReasonManual || decision.Reason == ReasonMerchantHistory
}

func Undecided[ID comparable]() Decision[ID] {
	return Decision[ID]{Reason: ReasonNone}
}

func Decide[ID comparable](evidence Evidence[ID]) Decision[ID] {
	switch {
	case evidence.Kind == ledger.Move:
		return Undecided[ID]()
	case evidence.PaymentChoice.Made:
		return Decision[ID]{Reason: ReasonManual, Chosen: evidence.PaymentChoice.Category}
	case evidence.PayeeChoice.Made:
		return Decision[ID]{Reason: ReasonMerchantHistory, Chosen: evidence.PayeeChoice.Category}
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

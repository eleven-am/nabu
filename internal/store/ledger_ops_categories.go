package store

import (
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

type eventCategory struct {
	id     golem.Null[golem.UUID]
	reason CategoryReason
}

type (
	categoryDecision = categories.Decision[golem.Null[golem.UUID]]
	categoryEvidence = categories.Evidence[golem.Null[golem.UUID]]
	categoryChoice   = categories.Choice[golem.Null[golem.UUID]]
)

var uncategorised = eventCategory{reason: CategoryReasonNone}

func (book ledgerBook) categoriesOf(events []ledger.Event) []eventCategory {
	decisions := make([]categoryDecision, len(events))
	for i, event := range events {
		if event.Kind == ledger.Purchase {
			decisions[i] = categories.Decide(book.evidenceOf(event))
		}
	}
	for i, event := range events {
		if event.Kind == ledger.Purchase {
			continue
		}
		evidence := book.evidenceOf(event)
		if event.Kind == ledger.Refund {
			evidence.Refunded = refundedDecision(events, decisions, event)
		}
		decisions[i] = categories.Decide(evidence)
	}
	assigned := make([]eventCategory, len(events))
	for i, decision := range decisions {
		assigned[i] = book.categoryOf(decision)
	}
	return assigned
}

func (book ledgerBook) evidenceOf(event ledger.Event) categoryEvidence {
	face := book.records[event.FaceRecordID]
	profile := book.profiles.profileOf(event.PayeeKey)
	return categoryEvidence{
		Kind:          event.Kind,
		PaymentChoice: book.paymentChoice(event),
		PayeeChoice:   book.payeeChoice(event),
		Payment: categories.EventEvidence{
			Meaning:              ledger.Meaning(book.accounts[face.AccountID].Bank, face.BankCode, face.Remittance),
			CompanyForm:          ledger.NamesCompany(face),
			MerchantCategoryCode: book.merchantCodeOf(event),
			Lookup:               profile.answers,
		},
	}
}

func (book ledgerBook) paymentChoice(event ledger.Event) categoryChoice {
	for _, recordID := range event.RecordIDs {
		if chosen, found := book.choices.byRecord[recordID]; found {
			return categoryChoice{Made: true, Category: chosen}
		}
	}
	return categoryChoice{}
}

func (book ledgerBook) payeeChoice(event ledger.Event) categoryChoice {
	ruled, found := book.choices.byPayee[event.PayeeKey]
	if !found || event.PayeeKey == "" {
		return categoryChoice{}
	}
	return categoryChoice{Made: true, Category: golem.Null[golem.UUID]{Value: ruled, Valid: true}}
}

func (book ledgerBook) merchantCodeOf(event ledger.Event) string {
	for _, recordID := range event.RecordIDs {
		if code := book.merchantCodes[recordID]; code != "" {
			return code
		}
	}
	return ""
}

func (book ledgerBook) categoryOf(decision categoryDecision) eventCategory {
	if decision.ByUser() {
		return chosenEventCategory(decision)
	}
	id, present := book.choices.builtins[decision.Key]
	if !present {
		return uncategorised
	}
	return eventCategory{id: golem.Null[golem.UUID]{Value: id, Valid: true}, reason: CategoryReason(decision.Reason)}
}

func chosenEventCategory(decision categoryDecision) eventCategory {
	return eventCategory{id: decision.Chosen, reason: CategoryReason(decision.Reason)}
}

func refundedDecision(events []ledger.Event, decisions []categoryDecision, refund ledger.Event) categoryDecision {
	latest := -1
	for i, event := range events {
		if event.Kind != ledger.Purchase {
			continue
		}
		if refund.RefundOfRecordID != "" && event.FaceRecordID == refund.RefundOfRecordID {
			return decisions[i]
		}
		if event.PayeeKey == refund.PayeeKey && refund.PayeeKey != "" && !event.Date.After(refund.Date) {
			latest = i
		}
	}
	if latest == -1 {
		return categories.Undecided[golem.Null[golem.UUID]]()
	}
	return decisions[latest]
}

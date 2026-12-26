package store

import (
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

// eventCategory is the category chosen for an event, or none, with the reason it was chosen.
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

// categoriesOf decides a category for every event, in the order of events. Purchases are decided first
// so that refunds can follow the category of the purchase they refund. It does not read or write
// storage.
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

// evidenceOf collects what decides an event's category: its kind, the user's choice for its records,
// the user's choice for its payee, the meaning of the face record's bank code and remittance, whether
// it names a company, its merchant category code and the provider's answers for its payee.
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

// paymentChoice returns the user's category choice for the first of the event's records that has one,
// or no choice.
func (book ledgerBook) paymentChoice(event ledger.Event) categoryChoice {
	for _, recordID := range event.RecordIDs {
		if chosen, found := book.choices.byRecord[recordID]; found {
			return categoryChoice{Made: true, Category: chosen}
		}
	}
	return categoryChoice{}
}

// payeeChoice returns the category the user's payee rule gives the event's payee, or no choice for a
// keyless event or a payee without such a rule.
func (book ledgerBook) payeeChoice(event ledger.Event) categoryChoice {
	ruled, found := book.choices.byPayee[event.PayeeKey]
	if !found || event.PayeeKey == "" {
		return categoryChoice{}
	}
	return categoryChoice{Made: true, Category: golem.Null[golem.UUID]{Value: ruled, Valid: true}}
}

// merchantCodeOf returns the first non-empty merchant category code among the event's records.
func (book ledgerBook) merchantCodeOf(event ledger.Event) string {
	for _, recordID := range event.RecordIDs {
		if code := book.merchantCodes[recordID]; code != "" {
			return code
		}
	}
	return ""
}

// categoryOf turns a decision into an event category. A decision made by the user keeps the chosen
// category. Otherwise the decision's key is looked up among the built-in categories and an unknown key
// leaves the event uncategorised.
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

// chosenEventCategory carries a user decision into the event row.
func chosenEventCategory(decision categoryDecision) eventCategory {
	return eventCategory{id: decision.Chosen, reason: CategoryReason(decision.Reason)}
}

// refundedDecision returns the decision of the purchase a refund refunds: the purchase whose face
// record the refund names, otherwise the last purchase, in event order, with the same non-empty payee
// key and a date not after the refund. It returns an undecided result when there is none.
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

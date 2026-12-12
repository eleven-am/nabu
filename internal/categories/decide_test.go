package categories

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

type categoryID string

func purchase(payment EventEvidence) Evidence[categoryID] {
	return Evidence[categoryID]{Kind: ledger.Purchase, Payment: payment}
}

func TestDecideFollowsOneOrderedPrecedence(t *testing.T) {
	wire := ledger.LineMeaning{Method: ledger.TransferMethod}
	full := Evidence[categoryID]{
		Kind:          ledger.Purchase,
		PaymentChoice: Choice[categoryID]{Made: true, Category: "mine"},
		PayeeChoice:   Choice[categoryID]{Made: true, Category: "payee"},
		Payment: EventEvidence{
			Meaning:              ledger.LineMeaning{Method: ledger.TransferMethod, Fee: true},
			MerchantCategoryCode: "5812",
			Lookup: LookupAnswers{
				Own:     LookupAnswer{Category: "travel", MerchantCategoryCode: "4814"},
				Members: []LookupAnswer{{Category: "education", MerchantCategoryCode: "8211"}},
			},
		},
	}
	steps := []struct {
		name   string
		remove func(*Evidence[categoryID])
		want   Decision[categoryID]
	}{
		{"your choice on the payment", func(*Evidence[categoryID]) {}, Decision[categoryID]{Reason: ReasonManual, Chosen: "mine"}},
		{"your category for the payee", func(e *Evidence[categoryID]) { e.PaymentChoice = Choice[categoryID]{} }, Decision[categoryID]{Reason: ReasonMerchantHistory, Chosen: "payee"}},
		{"the bank's wording", func(e *Evidence[categoryID]) { e.PayeeChoice = Choice[categoryID]{} }, Decision[categoryID]{Reason: ReasonBankWording, Key: FeesKey}},
		{"the bank's card code", func(e *Evidence[categoryID]) { e.Payment.Meaning = wire }, Decision[categoryID]{Reason: ReasonCardCategory, Key: "dining"}},
		{"the provider's own category", func(e *Evidence[categoryID]) { e.Payment.MerchantCategoryCode = "" }, Decision[categoryID]{Reason: ReasonDescriptorCategory, Key: "travel"}},
		{"the provider's own card code", func(e *Evidence[categoryID]) { e.Payment.Lookup.Own.Category = "" }, Decision[categoryID]{Reason: ReasonCardCategory, Key: "telecom"}},
		{"the members' agreed category", func(e *Evidence[categoryID]) { e.Payment.Lookup.Own.MerchantCategoryCode = "" }, Decision[categoryID]{Reason: ReasonDescriptorCategory, Key: "education"}},
		{"the members' agreed card code", func(e *Evidence[categoryID]) { e.Payment.Lookup.Members[0].Category = "" }, Decision[categoryID]{Reason: ReasonCardCategory, Key: "education"}},
		{"a person", func(e *Evidence[categoryID]) { e.Payment.Lookup = LookupAnswers{} }, Decision[categoryID]{Reason: ReasonPerson, Key: PeopleKey}},
		{"nothing", func(e *Evidence[categoryID]) { e.Payment.Meaning = ledger.LineMeaning{} }, Decision[categoryID]{Reason: ReasonNone}},
	}
	evidence := full
	evidence.Payment.Lookup.Members = append([]LookupAnswer(nil), full.Payment.Lookup.Members...)
	for _, step := range steps {
		step.remove(&evidence)
		if got := Decide(evidence); got != step.want {
			t.Errorf("%s: got %+v, want %+v", step.name, got, step.want)
		}
	}
}

func TestDecideLeavesAPaymentUncategorisedWhenYouChoseNoCategory(t *testing.T) {
	evidence := purchase(EventEvidence{})
	evidence.PaymentChoice = Choice[categoryID]{Made: true}
	evidence.PayeeChoice = Choice[categoryID]{Made: true, Category: "payee"}
	if got := Decide(evidence); got != (Decision[categoryID]{Reason: ReasonManual}) || got.Key != "" {
		t.Fatalf("got %+v, want your empty choice kept", got)
	}
}

func TestDecideTakesTheMembersCategoryOnlyWhenTheyAgree(t *testing.T) {
	agreeing := purchase(EventEvidence{Lookup: LookupAnswers{Members: []LookupAnswer{
		{Category: "travel"}, {}, {Category: "travel", Subcategory: "airlines"},
	}}})
	if got := Decide(agreeing); got.Key != "travel" || got.Reason != ReasonDescriptorCategory {
		t.Errorf("agreeing members: got %+v, want travel", got)
	}
	disagreeing := purchase(EventEvidence{Lookup: LookupAnswers{Members: []LookupAnswer{
		{Category: "travel"}, {Category: "shopping"},
	}}})
	if got := Decide(disagreeing); got.Reason != ReasonNone {
		t.Errorf("disagreeing members: got %+v, want no category", got)
	}
	ownWins := purchase(EventEvidence{Lookup: LookupAnswers{
		Own: LookupAnswer{Category: "shopping"}, Members: []LookupAnswer{{Category: "travel"}},
	}})
	if got := Decide(ownWins); got.Key != "shopping" {
		t.Errorf("own answer: got %+v, want shopping", got)
	}
}

func TestDecideKeepsRefundsIncomeAndMovesToTheirOwnRules(t *testing.T) {
	refunded := Decision[categoryID]{Reason: ReasonDescriptorCategory, Key: "travel"}
	refund := Evidence[categoryID]{Kind: ledger.Refund, Refunded: refunded, Payment: EventEvidence{}}
	if got := Decide(refund); got != refunded {
		t.Errorf("refund: got %+v, want its purchase's %+v", got, refunded)
	}
	income := Evidence[categoryID]{Kind: ledger.Income, Payment: EventEvidence{}}
	if got := Decide(income); got != (Decision[categoryID]{Reason: ReasonIncome, Key: IncomeKey}) {
		t.Errorf("income: got %+v, want income", got)
	}
	income.PayeeChoice = Choice[categoryID]{Made: true, Category: "payee"}
	if got := Decide(income); got.Reason != ReasonMerchantHistory {
		t.Errorf("income under your payee category: got %+v, want merchant history", got)
	}
	move := Evidence[categoryID]{Kind: ledger.Move, PaymentChoice: Choice[categoryID]{Made: true, Category: "mine"}}
	if got := Decide(move); got.Reason != ReasonNone {
		t.Errorf("move: got %+v, want none", got)
	}
}

func TestDecideHearsTheMembersOnlyWhenThePayeeHasNoAnswerOfItsOwn(t *testing.T) {
	evidence := purchase(EventEvidence{Lookup: LookupAnswers{
		Own: LookupAnswer{MerchantCategoryCode: "4814"}, Members: []LookupAnswer{{Category: "travel"}},
	}})
	if got := Decide(evidence); got.Key != "telecom" || got.Reason != ReasonCardCategory {
		t.Errorf("own card code with members' category: got %+v, want the payee's own telecom card code", got)
	}
	evidence.Payment.Lookup.Own = LookupAnswer{Category: "financial_services", Subcategory: "banks"}
	if got := Decide(evidence); got.Reason != ReasonNone {
		t.Errorf("own unmapped answer with members' category: got %+v, want no category", got)
	}
}

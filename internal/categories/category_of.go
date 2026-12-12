package categories

import (
	"slices"

	"github.com/eleven-am/nabu/internal/ledger"
)

type LookupAnswer struct {
	Category             string
	Subcategory          string
	MerchantCategoryCode string
}

type LookupAnswers struct {
	Own     LookupAnswer
	Members []LookupAnswer
}

type EventEvidence struct {
	Meaning              ledger.LineMeaning
	CompanyForm          bool
	MerchantCategoryCode string
	Lookup               LookupAnswers
}

func purchaseCategory(evidence EventEvidence) (Match, bool) {
	if key, found := bankTableCategory(evidence.Meaning); found {
		return Match{Key: key, Reason: ReasonBankWording}, true
	}
	if key, found := merchantCategoryKey(evidence.MerchantCategoryCode); found {
		return Match{Key: key, Reason: ReasonCardCategory}, true
	}
	if key := evidence.Lookup.agreed(LookupAnswer.category); key != "" {
		return Match{Key: key, Reason: ReasonDescriptorCategory}, true
	}
	if key := evidence.Lookup.agreed(LookupAnswer.cardCategory); key != "" {
		return Match{Key: key, Reason: ReasonCardCategory}, true
	}
	if evidence.Meaning.Method == ledger.TransferMethod && !evidence.business() {
		return Match{Key: PeopleKey, Reason: ReasonPerson}, true
	}
	return Match{}, false
}

func bankTableCategory(meaning ledger.LineMeaning) (string, bool) {
	switch {
	case meaning.Loan:
		return LoansKey, true
	case meaning.Fee:
		return FeesKey, true
	case meaning.Cash:
		return "cash", true
	}
	return "", false
}

func (answer LookupAnswer) category() string {
	key, _ := descriptorCategoryKey(answer.Category, answer.Subcategory)
	return key
}

func (answer LookupAnswer) cardCategory() string {
	key, _ := merchantCategoryKey(answer.MerchantCategoryCode)
	return key
}

func (answer LookupAnswer) answered() bool {
	return answer.Category != "" || answer.Subcategory != "" || answer.MerchantCategoryCode != ""
}

func (answers LookupAnswers) agreed(keyOf func(LookupAnswer) string) string {
	if answers.Own.answered() {
		return keyOf(answers.Own)
	}
	members := make([]string, len(answers.Members))
	for i, member := range answers.Members {
		members[i] = keyOf(member)
	}
	return ledger.MergedPayeeValue("", members)
}

func (answers LookupAnswers) answered() bool {
	return answers.Own.answered() || slices.ContainsFunc(answers.Members, LookupAnswer.answered)
}

func (evidence EventEvidence) business() bool {
	return evidence.CompanyForm || evidence.MerchantCategoryCode != "" || evidence.Lookup.answered()
}

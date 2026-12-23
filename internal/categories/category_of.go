package categories

import (
	"slices"

	"github.com/eleven-am/nabu/internal/ledger"
)

// LookupAnswer is what the merchant lookup reported for one payee: its category and
// subcategory and its card merchant category code. Empty fields were not reported.
type LookupAnswer struct {
	Category             string
	Subcategory          string
	MerchantCategoryCode string
}

// LookupAnswers holds the lookup answer for a payee itself and for the other payees
// merged into it.
type LookupAnswers struct {
	Own     LookupAnswer
	Members []LookupAnswer
}

// EventEvidence is what is known about one payment: the meaning read from the bank's
// wording, whether the payee's name looks like a company, the card merchant category
// code, and the merchant lookup's answers.
type EventEvidence struct {
	Meaning              ledger.LineMeaning
	CompanyForm          bool
	MerchantCategoryCode string
	Lookup               LookupAnswers
}

// purchaseCategory returns the category suggested by the payment's signals alone, trying
// the bank's wording, the card merchant code, the lookup's category and the lookup's
// card code in that order, and then a transfer to something that is not a business,
// which is filed under people. It reports false when no signal applies.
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

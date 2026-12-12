package categories

import (
	"testing"
	"unicode/utf8"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	maxBuiltinKeyLength  = 32
	maxBuiltinNameLength = 60
)

func TestCategoriesListsTheClosedBuiltinCatalogue(t *testing.T) {
	categories := Categories()
	if len(categories) != 20 {
		t.Fatalf("got %d built-in categories, want 20", len(categories))
	}
}

func TestEveryBuiltinCategoryFitsItsStoredColumns(t *testing.T) {
	for _, category := range Categories() {
		if category.Key == "" || category.Name == "" || category.Color == "" {
			t.Errorf("category %+v has an empty field", category)
		}
		if utf8.RuneCountInString(category.Key) > maxBuiltinKeyLength || utf8.RuneCountInString(category.Name) > maxBuiltinNameLength {
			t.Errorf("category %q exceeds its column length", category.Key)
		}
	}
}

func TestBuiltinCategoriesAreUniqueByKeyAndName(t *testing.T) {
	keys, names := map[string]bool{}, map[string]bool{}
	for _, category := range Categories() {
		if keys[category.Key] || names[category.Name] {
			t.Errorf("category %q repeats a key or name", category.Key)
		}
		keys[category.Key], names[category.Name] = true, true
	}
}

func TestBuiltinCategoriesHaveDistinctColoursAndLeaveAshToUncategorised(t *testing.T) {
	colours := map[string]string{}
	for _, category := range Categories() {
		if category.Color == "ash" {
			t.Errorf("%s uses ash, the colour the app draws Uncategorised in", category.Name)
		}
		if other, taken := colours[category.Color]; taken {
			t.Errorf("%s and %s share the colour %s", category.Name, other, category.Color)
		}
		colours[category.Color] = category.Name
	}
}

func TestCategoriesReturnsACopyCallersCannotUseToChangeTheCatalogue(t *testing.T) {
	Categories()[0].Name = "Changed"
	if Categories()[0].Name == "Changed" {
		t.Fatal("mutating the returned slice changed the catalogue")
	}
}

func TestLoansHaveTheirOwnColour(t *testing.T) {
	colours := map[string]string{}
	for _, category := range Categories() {
		if other, shared := colours[category.Color]; shared {
			t.Errorf("%q and %q share the colour %q", other, category.Key, category.Color)
		}
		colours[category.Color] = category.Key
	}
}

func TestPurchaseCategoryReadsTheBankTableFirst(t *testing.T) {
	cases := []struct {
		name    string
		meaning ledger.LineMeaning
		want    string
	}{
		{"loan wording or code", ledger.LineMeaning{Loan: true}, LoansKey},
		{"fee wording", ledger.LineMeaning{Fee: true}, FeesKey},
		{"cash wording", ledger.LineMeaning{Cash: true}, "cash"},
	}
	for _, tc := range cases {
		match, matched := purchaseCategory(EventEvidence{Meaning: tc.meaning, MerchantCategoryCode: "5411"})
		if !matched || match.Key != tc.want || match.Reason != ReasonBankWording {
			t.Errorf("%s: got %+v (%v), want %s by bank wording", tc.name, match, matched, tc.want)
		}
	}
}

func TestPurchaseCategoryFilesRepaymentWordingUnderLoans(t *testing.T) {
	meaning := ledger.Meaning("Revolut", ledger.BankCode{}, "Partial repayment")
	match, matched := purchaseCategory(EventEvidence{Meaning: meaning})
	if !matched || match.Key != LoansKey {
		t.Fatalf("got %+v (%v), want loans", match, matched)
	}
}

func TestPurchaseCategoryPrefersTheCardCodeThenTheLookupCategory(t *testing.T) {
	lookup := LookupAnswers{Own: LookupAnswer{Category: "travel"}}
	match, _ := purchaseCategory(EventEvidence{MerchantCategoryCode: "5812", Lookup: lookup})
	if match.Key != "dining" || match.Reason != ReasonCardCategory {
		t.Errorf("card code: got %+v, want dining by card category", match)
	}
	match, _ = purchaseCategory(EventEvidence{Lookup: lookup})
	if match.Key != "travel" || match.Reason != ReasonDescriptorCategory {
		t.Errorf("lookup: got %+v, want travel by descriptor category", match)
	}
	match, _ = purchaseCategory(EventEvidence{Lookup: LookupAnswers{Own: LookupAnswer{Category: "transfers"}}})
	if match.Key != TransfersKey {
		t.Errorf("transfer service: got %+v, want transfers", match)
	}
}

func TestPurchaseCategoryFilesWiresToPeopleWhoAreNotBusinesses(t *testing.T) {
	wire := ledger.LineMeaning{Method: ledger.TransferMethod}
	match, matched := purchaseCategory(EventEvidence{Meaning: wire})
	if !matched || match.Key != PeopleKey || match.Reason != ReasonPerson {
		t.Errorf("person: got %+v (%v), want people", match, matched)
	}
	for name, evidence := range map[string]EventEvidence{
		"company form": {CompanyForm: true, Meaning: wire},
		"card code":    {MerchantCategoryCode: "6513", Meaning: wire},
		"lookup":       {Lookup: LookupAnswers{Own: LookupAnswer{Subcategory: "home_and_furniture"}}, Meaning: wire},
	} {
		if match, _ := purchaseCategory(evidence); match.Key == PeopleKey {
			t.Errorf("%s: a business was filed under People", name)
		}
	}
	if match, matched := purchaseCategory(EventEvidence{Meaning: ledger.LineMeaning{Method: ledger.CardMethod}}); matched {
		t.Errorf("a card payment to an unknown name was filed under %+v", match)
	}
}

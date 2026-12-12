package merchants_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/merchants"
)

func TestOneBrandOnTwoCountrySitesMerges(t *testing.T) {
	cases := map[string][]merchants.PayeeWebsite{
		"Starbucks": {
			{PayeeKey: "starbucks", Name: "Starbucks", Website: "starbucks.com", Payments: 9, FirstSeen: seen("2025-01-01")},
			{PayeeKey: "starbucksukrlbgs", Name: "Starbucks Uk Rlbg S", Website: "starbucks.co.nz", Payments: 2, FirstSeen: seen("2026-02-01")},
		},
		"Amazon": {
			{PayeeKey: "amazonfr", Name: "Amazon Fr", Website: "amazon.fr", Payments: 5, FirstSeen: seen("2025-01-01")},
			{PayeeKey: "amazonde", Name: "Amazon.de Marketplace", Website: "amazon.de", Payments: 1, FirstSeen: seen("2026-02-01")},
		},
	}
	for brand, payees := range cases {
		merges := merchants.SharedWebsiteMerges(payees)
		if want := []merchants.WebsiteMerge{{PayeeKey: payees[1].PayeeKey, SameAs: payees[0].PayeeKey}}; !slices.Equal(merges, want) {
			t.Errorf("%s merges = %+v, want %+v", brand, merges, want)
		}
	}
}

func TestABrandSiteNeedsBothNamesToStartWithTheBrand(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "deltaairlines", Name: "Delta Air Lines", Website: "delta.com", Payments: 3, FirstSeen: seen("2025-01-01")},
		{PayeeKey: "fondsdelta", Name: "Fonds Delta", Website: "delta.fr", Payments: 3, FirstSeen: seen("2026-01-01")},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want a payee whose name does not start with the brand left apart", merges)
	}
}

func TestABrandIsAWholeLabelNotAPrefix(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "apple", Name: "Apple", Website: "apple.com", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "applebees", Name: "Applebees", Website: "applebees.com", FirstSeen: seen("2026-01-01")},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want apple and applebees apart", merges)
	}
}

func TestPaymentProcessorSitesNeverMergeAsABrand(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "paypal", Name: "PayPal", Website: "paypal.com", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "paypalde", Name: "PayPal Europe", Website: "paypal.de", FirstSeen: seen("2026-01-01")},
		{PayeeKey: "sumup", Name: "Sumup Shop", Website: "sumup.fr", FirstSeen: seen("2026-02-01")},
		{PayeeKey: "sumupcafe", Name: "Sumup Cafe", Website: "sumup.co.uk", FirstSeen: seen("2026-03-01")},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want payment processors never merged as one brand", merges)
	}
}

func TestKeepingAPayeeApartHoldsAgainstABrandSite(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "starbucks", Name: "Starbucks", Website: "starbucks.com", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "starbucksnz", Name: "Starbucks NZ", Website: "starbucks.co.nz", FirstSeen: seen("2026-01-01"), UserRuled: true},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want your keep-apart respected", merges)
	}
}

func TestABrandGroupShowsTheWebsiteOfItsMostPaidMember(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "starbucksnz", Name: "Starbucks NZ", Website: "starbucks.co.nz", Payments: 1, FirstSeen: seen("2025-01-01")},
		{PayeeKey: "starbucks", Name: "Starbucks", Website: "starbucks.com", Payments: 12, FirstSeen: seen("2025-06-01")},
		{PayeeKey: "starbucksparis", Name: "Starbucks Paris", Website: "starbucks.com", Payments: 4, FirstSeen: seen("2025-03-01")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "starbucks", SameAs: "starbucksparis"},
		{PayeeKey: "starbucksnz", SameAs: "starbucksparis"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want the group under the oldest payee on the most-paid member's starbucks.com", merges)
	}
}

func TestTwoUnrelatedBrandsOnOneLabelMergeUnlessTheirMerchantsDiffer(t *testing.T) {
	swissPost := merchants.PayeeWebsite{PayeeKey: "postch", Name: "Post CH", Website: "post.ch", Payments: 4, FirstSeen: seen("2025-01-01")}
	frenchShop := merchants.PayeeWebsite{PayeeKey: "postboutique", Name: "Post Boutique", Website: "post.fr", Payments: 1, FirstSeen: seen("2026-01-01")}

	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{swissPost, frenchShop})
	if want := []merchants.WebsiteMerge{{PayeeKey: "postboutique", SameAs: "postch"}}; !slices.Equal(merges, want) {
		t.Fatalf("without merchant names, merges = %+v, want the shared label to join them as one brand, a merge that lapses and that you can keep apart", merges)
	}

	swissPost.Merchant, frenchShop.Merchant = "Die Schweizerische Post", "Post Boutique Paris"
	if merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{swissPost, frenchShop}); len(merges) != 0 {
		t.Fatalf("with different merchant names, merges = %+v, want them kept apart", merges)
	}
}

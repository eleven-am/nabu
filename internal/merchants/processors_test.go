package merchants_test

import (
	"slices"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/merchants"
)

func seen(date string) time.Time {
	at, err := time.Parse(time.DateOnly, date)
	if err != nil {
		panic(err)
	}
	return at
}

func TestRegistrableDomainDropsSubdomainsAndKeepsThePublicSuffix(t *testing.T) {
	cases := map[string]string{
		"anthropic.com":         "anthropic.com",
		"Billing.Anthropic.com": "anthropic.com",
		" claude.ai ":           "claude.ai",
		"shop.example.co.uk":    "example.co.uk",
	}
	for domain, want := range cases {
		if got, ok := merchants.RegistrableDomain(domain); !ok || got != want {
			t.Errorf("RegistrableDomain(%q) = %q, %v; want %q", domain, got, ok, want)
		}
	}
	for _, domain := range []string{"", "co.uk", "com"} {
		if got, ok := merchants.RegistrableDomain(domain); ok {
			t.Errorf("RegistrableDomain(%q) = %q, want no registrable domain", domain, got)
		}
	}
}

func TestTwoPayeesOnOneWebsiteMergeIntoTheOlder(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "anthropicireland", Website: "www.anthropic.com", FirstSeen: seen("2026-03-01")},
		{PayeeKey: "anthropic", Website: "anthropic.com", FirstSeen: seen("2025-11-02")},
		{PayeeKey: "claudeaisubscription", Website: "claude.ai", FirstSeen: seen("2025-12-01")},
		{PayeeKey: "anthropicusage", Website: "billing.anthropic.com", FirstSeen: seen("2026-05-01")},
		{PayeeKey: "nowebsite", FirstSeen: seen("2024-01-01")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "anthropicireland", SameAs: "anthropic"},
		{PayeeKey: "anthropicusage", SameAs: "anthropic"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want %+v", merges, want)
	}
}

func TestSameDayPayeesMergeIntoTheFirstKey(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "servicenavigo", Website: "navigo.fr", FirstSeen: seen("2026-01-01")},
		{PayeeKey: "navigo", Website: "navigo.fr", FirstSeen: seen("2026-01-01")},
	})
	if want := []merchants.WebsiteMerge{{PayeeKey: "servicenavigo", SameAs: "navigo"}}; !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want %+v", merges, want)
	}
}

func TestANeverMergeWebsiteDoesNotMerge(t *testing.T) {
	for _, website := range []string{"paiement.fr", "www.paypal.com", "sumup.com", "squareup.com", "stripe.com", "lydia-app.com", "www.feverup.com"} {
		merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
			{PayeeKey: "oeuflacreperie", Website: website, FirstSeen: seen("2026-01-01")},
			{PayeeKey: "harborgrill", Website: website, FirstSeen: seen("2026-02-01")},
		})
		if len(merges) != 0 {
			t.Errorf("%s merged %+v, want nothing", website, merges)
		}
	}
}

func TestAWebsiteTheLookupNamesAsTheProcessorDoesNotMerge(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "shopone", Website: "mollie.com", Processor: "Mollie", FirstSeen: seen("2026-01-01")},
		{PayeeKey: "shoptwo", Website: "mollie.com", FirstSeen: seen("2026-02-01")},
	})
	if len(merges) != 0 {
		t.Fatalf("processor website merged %+v, want nothing", merges)
	}
}

func TestAKeepApartRuleIsRespected(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "anthropic", Website: "anthropic.com", FirstSeen: seen("2025-11-02")},
		{PayeeKey: "anthropicireland", Website: "anthropic.com", FirstSeen: seen("2026-03-01"), UserRuled: true},
		{PayeeKey: "anthropicusage", Website: "anthropic.com", FirstSeen: seen("2026-05-01")},
	})
	if want := []merchants.WebsiteMerge{{PayeeKey: "anthropicusage", SameAs: "anthropic"}}; !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want %+v", merges, want)
	}
}

func TestDifferentMerchantsOnOneWebsiteStayApart(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "uber", Website: "uber.com", Merchant: "Uber", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "ubertrip", Website: "uber.com", Merchant: "UBER", FirstSeen: seen("2025-03-01")},
		{PayeeKey: "ubereats", Website: "www.uber.com", Merchant: "Uber Eats", FirstSeen: seen("2025-02-01")},
		{PayeeKey: "pmntsbveats", Website: "uber.com", Merchant: "Uber Eats", FirstSeen: seen("2025-04-01")},
		{PayeeKey: "ubrpending", Website: "uber.com", FirstSeen: seen("2025-05-01")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "pmntsbveats", SameAs: "ubereats"},
		{PayeeKey: "ubertrip", SameAs: "uber"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want each merchant kept to itself and the unnamed payee left alone", merges)
	}
}

func TestPayeesWithoutAProviderMerchantStillMergeWithTheOneNamedMerchant(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "netflix", Website: "netflix.com", Merchant: "Netflix", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "netflixcom", Website: "netflix.com", FirstSeen: seen("2025-02-01")},
	})
	if want := []merchants.WebsiteMerge{{PayeeKey: "netflixcom", SameAs: "netflix"}}; !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want %+v", merges, want)
	}
}

func TestPayeesSharingADomainOrADescriptorWebsiteAreOneMerchant(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "anthropic", Website: "anthropic.com", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2025-11-02")},
		{PayeeKey: "anthropicireland", Website: "anthropic.com", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-03-01")},
		{PayeeKey: "anthropicclaudesub", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-08-24")},
		{PayeeKey: "anthropicpbc", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-02-01")},
		{PayeeKey: "claudesub", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2025-12-01")},
		{PayeeKey: "anthropicirelandlimited", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-05-01")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "anthropicclaudesub", SameAs: "anthropic"},
		{PayeeKey: "anthropicireland", SameAs: "anthropic"},
		{PayeeKey: "anthropicirelandlimited", SameAs: "anthropic"},
		{PayeeKey: "anthropicpbc", SameAs: "anthropic"},
		{PayeeKey: "claudesub", SameAs: "anthropic"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want every Anthropic payee under one root", merges)
	}
}

func TestADescriptorWebsiteLinksPayeesWhoseDomainsDiffer(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "claudesub", Website: "claude.ai", FirstSeen: seen("2025-12-01")},
		{PayeeKey: "anthropicpbc", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-02-01")},
		{PayeeKey: "anthropic", Website: "anthropic.com", FirstSeen: seen("2026-03-01")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "anthropic", SameAs: "claudesub"},
		{PayeeKey: "anthropicpbc", SameAs: "claudesub"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want the chain through the descriptor website joined under the oldest", merges)
	}
}

func TestAProcessorDescriptorWebsiteDoesNotChainMerchants(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "shopone", Website: "shopone.fr", DescriptorWebsite: "mollie.com", Processor: "Mollie", FirstSeen: seen("2026-01-01")},
		{PayeeKey: "shoptwo", Website: "shoptwo.fr", DescriptorWebsite: "mollie.com", FirstSeen: seen("2026-02-01")},
		{PayeeKey: "cafeone", Website: "cafeone.fr", DescriptorWebsite: "paypal.com", Processor: "PayPal", FirstSeen: seen("2026-01-01")},
		{PayeeKey: "cafetwo", Website: "cafetwo.fr", DescriptorWebsite: "paypal.com", Processor: "PayPal", FirstSeen: seen("2026-02-01")},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want no merchants chained through a processor's website", merges)
	}
}

func TestAKeepApartRuleHoldsAgainstADescriptorWebsite(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "anthropic", Website: "anthropic.com", FirstSeen: seen("2025-11-02")},
		{PayeeKey: "claudesub", Website: "claude.ai", DescriptorWebsite: "anthropic.com", FirstSeen: seen("2026-03-01"), UserRuled: true},
	})
	if len(merges) != 0 {
		t.Fatalf("merges = %+v, want the payee you kept apart left alone", merges)
	}
}

func TestAnUnnamedPayeeDoesNotBridgeTwoNamedMerchants(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "primevideo", Website: "primevideo.com", Merchant: "Prime Video", FirstSeen: seen("2025-01-01")},
		{PayeeKey: "amazon", Website: "amazon.fr", Merchant: "Amazon", FirstSeen: seen("2025-02-01")},
		{PayeeKey: "amznmktp", Website: "amazon.fr", DescriptorWebsite: "primevideo.com", FirstSeen: seen("2025-03-01")},
	})
	if want := []merchants.WebsiteMerge{{PayeeKey: "amznmktp", SameAs: "primevideo"}}; !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want the unnamed payee with the earliest merchant and Amazon kept apart from Prime Video", merges)
	}
}

func TestAPayeeNeverSeenOnTheLedgerIsNotTheRoot(t *testing.T) {
	merges := merchants.SharedWebsiteMerges([]merchants.PayeeWebsite{
		{PayeeKey: "anthropicusage", Website: "anthropic.com"},
		{PayeeKey: "anthropicireland", Website: "anthropic.com", FirstSeen: seen("2026-03-01")},
		{PayeeKey: "anthropic", Website: "anthropic.com", FirstSeen: seen("2025-11-02")},
	})
	want := []merchants.WebsiteMerge{
		{PayeeKey: "anthropicireland", SameAs: "anthropic"},
		{PayeeKey: "anthropicusage", SameAs: "anthropic"},
	}
	if !slices.Equal(merges, want) {
		t.Fatalf("merges = %+v, want the payee with no ledger records merged under the oldest seen one", merges)
	}
}

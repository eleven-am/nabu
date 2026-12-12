package merchants_test

import (
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/merchants"
)

func TestSearchNameDropsTrailingStoreNumbers(t *testing.T) {
	cases := map[string]string{
		"CARREFOUR MARKET 1234":  "carrefour market",
		"Netflix.com":            "netflix.com",
		"ANTHROPIC, PBC":         "anthropic, pbc",
		"shop #4821":             "shop",
		"uber":                   "uber",
		"ab":                     "",
		"12345":                  "",
		"":                       "",
		"a1":                     "",
		strings.Repeat("a", 256): "",
	}
	for key, want := range cases {
		if got := merchants.SearchName(key); got != want {
			t.Errorf("SearchName(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestNamesBrandAcceptsABrandThatIsTheLeadingWholeWordsOfTheName(t *testing.T) {
	cases := []struct {
		name  string
		payee string
		brand string
	}{
		{"equal names", "Netflix", "Netflix"},
		{"first word of a longer name", "EDF clients particuliers", "EDF"},
		{"first word of a store name", "Carrefour City", "Carrefour"},
		{"first words of a longer name", "Carrefour Market Paris", "Carrefour Market"},
		{"punctuation in the brand is ignored", "sweetgreen", "Sweet-Green"},
		{"a domain-like name", "Netflix.com", "Netflix"},
	}
	for _, tc := range cases {
		if !merchants.NamesBrand(tc.payee, tc.brand) {
			t.Errorf("%s: %q vs %q rejected", tc.name, tc.payee, tc.brand)
		}
	}
}

func TestNamesBrandRejectsPartialWordsAndOtherBrands(t *testing.T) {
	cases := []struct {
		name  string
		payee string
		brand string
	}{
		{"brand is only the start of a word", "Royal Canin", "Roy"},
		{"brand is only the start of a person's name", "leomorel", "Leo"},
		{"different brand", "Lidl", "Aldi"},
		{"brand longer than the name", "Uber", "Uber Eats"},
		{"brand only names a later word", "Grand Cafe", "Cafe"},
		{"brand too short to be distinctive", "Ne Store", "Ne"},
		{"empty brand", "Netflix", ""},
		{"empty name", "", "Netflix"},
	}
	for _, tc := range cases {
		if merchants.NamesBrand(tc.payee, tc.brand) {
			t.Errorf("%s: %q vs %q accepted", tc.name, tc.payee, tc.brand)
		}
	}
}

func TestMentionsNameFindsANameMadeOfWholeWordsAnywhereInTheText(t *testing.T) {
	cases := []struct {
		text      string
		name      string
		mentioned bool
	}{
		{"PAYPAL *NETFLIX COM", "Netflix", true},
		{"PROCESSOR *LOCAL SERVICE", "Local Service", true},
		{"SUMUP *LOCALSERVICE", "Local Service", true},
		{"PROCESSOR *LOCALS", "Local", false},
		{"PROCESSOR *STATEMENT", "Example Merchant", false},
		{"AB", "AB", false},
	}
	for _, tc := range cases {
		if got := merchants.MentionsName(tc.text, tc.name); got != tc.mentioned {
			t.Errorf("MentionsName(%q, %q) = %t, want %t", tc.text, tc.name, got, tc.mentioned)
		}
	}
}

func TestNoMatchIsRetriedAfterThirtyDays(t *testing.T) {
	now := time.Date(2026, time.December, 5, 12, 0, 0, 0, time.UTC)
	want := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	if got := merchants.NoMatchRetryAt(now); !got.Equal(want) {
		t.Fatalf("NoMatchRetryAt = %s, want %s", got, want)
	}
}

func TestNormalizeDomainAcceptsBareHostnames(t *testing.T) {
	cases := map[string]string{
		"example.com":        "example.com",
		"  Example.COM  ":    "example.com",
		"shop.example.co.uk": "shop.example.co.uk",
		"my-shop.io":         "my-shop.io",
	}
	for raw, want := range cases {
		got, err := merchants.NormalizeDomain(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestNormalizeDomainRefusesAnythingButABareHostname(t *testing.T) {
	cases := []string{
		"", "example", "https://example.com", "example.com/path", "example.com:8080",
		"exa mple.com", "-bad.example.com", "bad-.example.com", "example..com", "example.c0m",
		"user@example.com", "192.168.0.1", "exa_mple.com",
	}
	for _, raw := range cases {
		if got, err := merchants.NormalizeDomain(raw); err == nil {
			t.Errorf("NormalizeDomain(%q) = %q, want a refusal", raw, got)
		}
	}
}

func TestDomainNamesBrandComparesTheRegistrableLabelOnly(t *testing.T) {
	cases := []struct {
		domain, brand string
		want          bool
	}{
		{"stripe.com", "Stripe", true},
		{"checkout.stripe.com", "Stripe", true},
		{"pay.sumup.com", "SumUp", true},
		{"squareup.com", "Square", true},
		{"squarespace.com", "Square", false},
		{"amazon.com", "Amazon Pay", false},
		{"apple.com", "Apple Pay", false},
		{"google.com", "Google Pay", false},
		{"shop.co.uk", "Shop", true},
		{"localhost", "Local", false},
	}
	for _, tc := range cases {
		if got := merchants.DomainNamesBrand(tc.domain, tc.brand); got != tc.want {
			t.Errorf("DomainNamesBrand(%q, %q) = %v, want %v", tc.domain, tc.brand, got, tc.want)
		}
	}
}

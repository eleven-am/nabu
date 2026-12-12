package store_test

import (
	"math"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/store"
)

func TestDescriptorResultAcceptancePolicy(t *testing.T) {
	merchant := func(id, name, website string) *descriptorapi.Merchant {
		return &descriptorapi.Merchant{ID: id, Name: name, Website: website}
	}
	cases := []struct {
		name       string
		result     descriptorapi.Result
		bankName   string
		descriptor string
		want       store.DescriptorMatch
		accepted   bool
	}{
		{"verified merchant with an id", descriptorapi.Result{Merchant: merchant("m1", "Netflix", "https://www.netflix.com/fr"), Kind: "purchase", Confidence: .2, Verified: true},
			"Netflixcom", "PAYPAL *NETFLIXCOM", store.DescriptorMatch{Name: "Netflix", Domain: "netflix.com"}, true},
		{"verified refund", descriptorapi.Result{Merchant: merchant("m1", "Netflix", ""), Kind: "refund", Verified: true},
			"Netflixcom", "PAYPAL *NETFLIXCOM", store.DescriptorMatch{Name: "Netflix"}, true},
		{"unverified name matching the bank text", descriptorapi.Result{Merchant: merchant("", "Local Service", "localservice.example"), Kind: "purchase", Confidence: .85},
			"Local Service Paris", "LOCAL SERVICE PARIS", store.DescriptorMatch{Name: "Local Service", Domain: "localservice.example"}, true},
		{"unverified at the minimum confidence", descriptorapi.Result{Merchant: merchant("", "Local Service", ""), Kind: "purchase", Confidence: .5},
			"Local Service", "LOCAL SERVICE", store.DescriptorMatch{Name: "Local Service"}, true},
		{"verified without an id is treated as unverified", descriptorapi.Result{Merchant: merchant("", "Guessed Name", ""), Kind: "purchase", Confidence: .95, Verified: true},
			"Statement", "PROCESSOR *STATEMENT", store.DescriptorMatch{}, false},
		{"unverified below the minimum confidence", descriptorapi.Result{Merchant: merchant("", "Local Service", ""), Kind: "purchase", Confidence: .49},
			"Local Service", "LOCAL SERVICE", store.DescriptorMatch{}, false},
		{"unverified name the bank text does not mention", descriptorapi.Result{Merchant: merchant("", "Guessed Name", "guessed.example"), Kind: "purchase", Confidence: .85},
			"Unverified", "PROCESSOR *UNVERIFIED", store.DescriptorMatch{}, false},
		{"unverified name matching only part of a word", descriptorapi.Result{Merchant: merchant("", "Local", ""), Kind: "purchase", Confidence: .85},
			"Locals", "PROCESSOR *LOCALS", store.DescriptorMatch{}, false},
		{"invalid confidence", descriptorapi.Result{Merchant: merchant("", "Local Service", ""), Kind: "purchase", Confidence: math.NaN()},
			"Local Service", "LOCAL SERVICE", store.DescriptorMatch{}, false},
		{"item error", descriptorapi.Result{Merchant: merchant("m1", "Netflix", ""), Kind: "purchase", Verified: true, Error: &descriptorapi.ItemError{Code: "invalid_request"}},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"no merchant", descriptorapi.Result{Kind: "purchase", Confidence: 0},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"a transfer", descriptorapi.Result{Merchant: merchant("m1", "Netflix", ""), Kind: "transfer", Verified: true},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"a pre-authorisation", descriptorapi.Result{Merchant: merchant("m1", "Netflix", ""), Kind: "preauth", Verified: true},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"unusable name", descriptorapi.Result{Merchant: merchant("m1", " - ", ""), Kind: "purchase", Verified: true},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"overlong name", descriptorapi.Result{Merchant: merchant("m1", strings.Repeat("a", 161), ""), Kind: "purchase", Verified: true},
			"Netflix", "NETFLIX", store.DescriptorMatch{}, false},
		{"names the reported processor", descriptorapi.Result{Merchant: merchant("p1", "PayPal Holdings", ""), Processor: "PayPal", Kind: "purchase", Verified: true},
			"Payment", "PAYPAL *PAYMENT", store.DescriptorMatch{}, false},
		{"processor reports a longer name", descriptorapi.Result{Merchant: merchant("p1", "PayPal", ""), Processor: "PayPal Payments", Kind: "purchase", Verified: true},
			"Processing", "PAYPAL *PROCESSING", store.DescriptorMatch{}, false},
		{"names the statement's processor", descriptorapi.Result{Merchant: merchant("p1", "Sumup", ""), Kind: "purchase", Verified: true},
			"Cafe", "SUMUP *CAFE", store.DescriptorMatch{}, false},
		{"real Spotify answer, verified below the unverified threshold", descriptorapi.Result{Descriptor: "SPOTIFYFR STOCKHOLM", Normalized: "SPOTIFYFR",
			Merchant: merchant("mer_01M4TMV00GR9DYM599BTXYHZHA", "Spotify", "https://spotify.com"), Kind: "purchase", Confidence: .783, Verified: true},
			"Spotifyfr Stockholm", "SPOTIFYFR STOCKHOLM", store.DescriptorMatch{Name: "Spotify", Domain: "spotify.com"}, true},
		{"provider echoing the descriptor back is no evidence for its merchant", descriptorapi.Result{Descriptor: "PAYPAL *PMNTSBVEATS", Normalized: "PMNTSBVEATS",
			Merchant: merchant("", "Uber Eats", "https://www.ubereats.com"), Processor: "PayPal", Kind: "purchase", Confidence: .95},
			"Pmntsbveats", "PAYPAL *PMNTSBVEATS", store.DescriptorMatch{}, false},
		{"unverified merchant whose website names the descriptor", descriptorapi.Result{Descriptor: "CARTE PETITBISTROT", Normalized: "PETITBISTROT",
			Merchant: merchant("", "Le Petit Bistrot", "https://www.petitbistrot.fr"), Kind: "purchase", Confidence: .6},
			"Petitbistrot", "CARTE PETITBISTROT", store.DescriptorMatch{Name: "Le Petit Bistrot", Domain: "petitbistrot.fr"}, true},
		{"unverified merchant named in the descriptor but not the bank name", descriptorapi.Result{Normalized: "AKWABBA",
			Merchant: merchant("", "Akwabba", ""), Kind: "purchase", Confidence: .6},
			"Paiement", "AKWABBA", store.DescriptorMatch{Name: "Akwabba"}, true},
		{"real EDF answer", descriptorapi.Result{Descriptor: "EDF clients particuliers", Normalized: "EDF CLIENTS PARTICULIERS",
			Merchant: merchant("", "EDF", "https://particulier.edf.fr"), Kind: "purchase", Confidence: .85},
			"Edf Clients Particuliers", "EDF clients particuliers", store.DescriptorMatch{Name: "EDF", Domain: "particulier.edf.fr"}, true},
		{"unverified normalized match below 0.8", descriptorapi.Result{Normalized: "PMNTSBVEATS",
			Merchant: merchant("", "Uber Eats", "https://www.ubereats.com"), Processor: "PayPal", Kind: "purchase", Confidence: .79},
			"Pmntsbveats", "PAYPAL *PMNTSBVEATS", store.DescriptorMatch{}, false},
		{"normalized text the descriptor does not contain", descriptorapi.Result{Normalized: "SOMETHING ELSE",
			Merchant: merchant("", "Uber Eats", ""), Kind: "purchase", Confidence: .95},
			"Pmntsbveats", "PAYPAL *PMNTSBVEATS", store.DescriptorMatch{}, false},
		{"normalized match for a transfer", descriptorapi.Result{Normalized: "PMNTSBVEATS",
			Merchant: merchant("", "Uber Eats", ""), Kind: "transfer", Confidence: .95},
			"Pmntsbveats", "PAYPAL *PMNTSBVEATS", store.DescriptorMatch{}, false},
		{"Apple billing as its own processor", descriptorapi.Result{Merchant: merchant("m1", "Apple", "https://apple.com"), Processor: "Apple", Kind: "purchase", Confidence: .97, Verified: true},
			"Apple.com/Bill", "APPLE.COM/BILL HOLLYHILL", store.DescriptorMatch{Name: "Apple", Domain: "apple.com"}, true},
		{"Google One sold through Google", descriptorapi.Result{Merchant: merchant("m1", "Google One", "https://one.google.com"), Processor: "Google", Kind: "purchase", Confidence: .97, Verified: true},
			"Google Services", "GOOGLE *GOOGLE ONE", store.DescriptorMatch{Name: "Google One", Domain: "one.google.com"}, true},
		{"Anthropic before its own star", descriptorapi.Result{Merchant: merchant("m1", "Anthropic", "https://anthropic.com"), Kind: "purchase", Confidence: .97, Verified: true},
			"Claude Sub", "ANTHROPIC* CLAUDE SUB", store.DescriptorMatch{Name: "Anthropic", Domain: "anthropic.com"}, true},
		{"OpenAI before its own star", descriptorapi.Result{Merchant: merchant("m1", "OpenAI", "https://openai.com"), Kind: "purchase", Confidence: .9, Verified: true},
			"Chatgpt Subscr", "OPENAI *CHATGPT SUBSCR", store.DescriptorMatch{Name: "OpenAI", Domain: "openai.com"}, true},
		{"PayPal answered for a generic PayPal line", descriptorapi.Result{Merchant: merchant("m1", "PayPal", "https://paypal.com"), Processor: "PayPal", Kind: "purchase", Confidence: .97, Verified: true},
			"Paypal", "PAYPAL *PAIEMENT 4X", store.DescriptorMatch{}, false},
		{"PayPal answered for PayPal's own direct debit", descriptorapi.Result{Merchant: merchant("m1", "PayPal", "https://paypal.com"), Kind: "purchase", Confidence: .97, Verified: true},
			"Paypal Europe", "PayPal Europe S.a.r.l. et Cie", store.DescriptorMatch{Name: "PayPal", Domain: "paypal.com"}, true},
		{"Klarna answered for a line Klarna carried", descriptorapi.Result{Merchant: merchant("m1", "Klarna", "https://klarna.com"), Processor: "Klarna", Kind: "purchase", Confidence: .97, Verified: true},
			"Airbnb", "KLARNA*AIRBNB", store.DescriptorMatch{}, false},
		{"Adyen answered for a line Adyen carried", descriptorapi.Result{Merchant: merchant("m1", "Adyen", "https://adyen.com"), Processor: "Adyen", Kind: "purchase", Confidence: .97, Verified: true},
			"Booking.Com Adyen", "BOOKING.COM ADYEN", store.DescriptorMatch{}, false},
		{"Mollie answered for a line Mollie carried", descriptorapi.Result{Merchant: merchant("m1", "Mollie", "https://mollie.com"), Processor: "Mollie", Kind: "purchase", Confidence: .97, Verified: true},
			"The Roof Lyon Via Mollie", "The Roof Lyon via Mollie", store.DescriptorMatch{}, false},
		{"website with a port is dropped", descriptorapi.Result{Merchant: merchant("m1", "Netflix", "https://netflix.com:8443"), Kind: "purchase", Verified: true},
			"Netflix", "NETFLIX", store.DescriptorMatch{Name: "Netflix"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, accepted := store.AcceptDescriptorResult(tc.result, tc.bankName, tc.descriptor)
			if accepted != tc.accepted || got != tc.want {
				t.Fatalf("AcceptDescriptorResult = %+v, %t; want %+v, %t", got, accepted, tc.want, tc.accepted)
			}
		})
	}
}

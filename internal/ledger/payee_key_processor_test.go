package ledger_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestAProcessorDescriptorNamesThePayeeWhenTheCounterpartyIsTheProcessor(t *testing.T) {
	cases := []struct {
		shape        string
		counterparty string
		remittance   string
		key          string
	}{
		{"Cloudflare through a PayPal merchant account", "MARK PAYPAL PPPL", "PAYPAL *CLOUDFLARE      4029357733", "cloudflare"},
		{"Pay in 4 from the sync", "PAYPAL", "PAYPAL *PAIEMENT 4X     4089674122", "paiement4x"},
		{"Pay in 4 named by the processor descriptor alone", "Paypal *paiement 4x", "Paypal *paiement 4x", "paiement4x"},
		{"Pay in 4 on a card line", "", "CARTE 23/09/26 PAYPAL *PAIEMENT 4X", "paiement4x"},
		{"PayPal Credit", "PAYPAL", "PAYPAL *PAYPAL CREDIT   4089674122", "paypalcredit"},
	}
	for _, tc := range cases {
		if got := ledger.PayeeKeyOf(payment(tc.counterparty, tc.remittance)); got != tc.key {
			t.Errorf("%s: PayeeKeyOf(%q, %q) = %q, want %q", tc.shape, tc.counterparty, tc.remittance, got, tc.key)
		}
	}
}

func TestAProcessorDescriptorKeepsTheKeysOfLinesAlreadyNamingTheirMerchant(t *testing.T) {
	cases := []struct {
		counterparty string
		remittance   string
		key          string
	}{
		{"PMNTSBVEATS", "PAYPAL *PMNTSBVEATS     4029357733", "pmntsbveats"},
		{"UBERPAYMENT", "PAYPAL *UBERPAYMENT     4029357733", "uberpayment"},
		{"", "CARTE 09/06/26 PAYPAL *OPENAI *CHATGPT S", "openaichatgpts"},
		{"", "CARTE 26/06/26 PAYPAL *GOOGLE YOUTUBE SU", "googleyoutubesu"},
		{"BOOKING", "PAYPAL *BOOKING HOTEL A 4029357733", "booking"},
		{"HVVSWITCH", "PAYPAL *HVVSWITCH       61968012622", "hvvswitch"},
		{"OVH", "PAYPAL *OVH             0820320363", "ovh"},
		{"RUE DU COMMERCE", "PAYPAL *RDC             0899000123", "rueducommerce"},
		{"", "VIR INST PAYPAL", "paypal"},
		{"Paypal *morelhenri4", "Paypal *morelhenri4", "paypal"},
	}
	for _, tc := range cases {
		if got := ledger.PayeeKeyOf(payment(tc.counterparty, tc.remittance)); got != tc.key {
			t.Errorf("PayeeKeyOf(%q, %q) = %q, want %q", tc.counterparty, tc.remittance, got, tc.key)
		}
	}
}

func TestTruncatedCompanyFormsLeaveOneSepaPayee(t *testing.T) {
	for _, remittance := range []string{
		"PRLV SEPA PayPal (Europe) S.a r.l. et Ci | 1093715280463 PAYPAL | IDFSDD260224030108KMW4FR29074615832 | RUM 7KDM4381TB92W",
		"PRLV SEPA PayPal Europe S.a.r.l. et Cie | 100000839206175 | 1052847390261 | RUM 7KDM4381TB92W",
	} {
		if got := ledger.PayeeKeyOf(payment("", remittance)); got != "paypaleurope" {
			t.Errorf("PayeeKeyOf(%q) = %q, want paypaleurope", remittance, got)
		}
	}
}

func TestAPaymentProcessorIsKnownByItsNameOnly(t *testing.T) {
	for name, want := range map[string]bool{"PayPal": true, "PAYPAL": true, "SumUp": true, "Klarna": true, "Adyen": true, "PayPal Credit": false, "Apple": false, "Google": false} {
		if got := ledger.IsPaymentProcessor(name); got != want {
			t.Errorf("IsPaymentProcessor(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPaymentWebsitesAreEveryProcessorSiteAndTheGatewaySites(t *testing.T) {
	websites := ledger.PaymentWebsites()
	for _, processor := range ledger.PaymentProcessors() {
		if !slices.Contains(websites, processor.Website) {
			t.Errorf("PaymentWebsites() = %v, missing %s for %s", websites, processor.Website, processor.Name)
		}
	}
	if !slices.Contains(websites, "paiement.fr") {
		t.Errorf("PaymentWebsites() = %v, missing the paiement.fr gateway", websites)
	}
	if want := len(ledger.PaymentProcessors()) + 1; len(websites) != want {
		t.Errorf("PaymentWebsites() has %d sites, want %d", len(websites), want)
	}
}

func TestAWebAddressNamingTheMerchantIsItsDescriptor(t *testing.T) {
	cases := []struct {
		record ledger.Record
		want   string
	}{
		{payment("APPLE.COM/BILL", "APPLE.COM/BILL          HOLLYHILL"), "APPLE.COM/BILL HOLLYHILL"},
		{payment("", "CARTE 15/09/26 APPLE.COM/BILL CB*9012"), "APPLE.COM/BILL"},
		{payment("GOOGLE SERVICES", "GOOGLE *GOOGLE ONE      G.CO/HELPPAY#"), "GOOGLE *GOOGLE ONE"},
		{payment("Free Mobile", "ECH/031226 REF 0099887766"), "Free Mobile"},
	}
	for _, tc := range cases {
		if got := ledger.DescriptorText(tc.record); got != tc.want {
			t.Errorf("DescriptorText(%q, %q) = %q, want %q", tc.record.CreditorName, tc.record.Remittance, got, tc.want)
		}
	}
}

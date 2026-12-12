package ledger

import "testing"

func TestPaymentIntermediariesRejectMalformedData(t *testing.T) {
	for name, data := range map[string]string{
		"not json":                 `{`,
		"an unknown field":         `{"processors": [], "gatewayWebsites": [], "banks": []}`,
		"a processor with no site": `{"processors": [{"name": "PayPal"}], "gatewayWebsites": []}`,
		"a processor with no name": `{"processors": [{"website": "paypal.com"}], "gatewayWebsites": []}`,
		"an empty gateway website": `{"processors": [], "gatewayWebsites": [""]}`,
		"trailing content":         `{"processors": [], "gatewayWebsites": []} {}`,
		"trailing text":            `{"processors": [], "gatewayWebsites": []} x`,
	} {
		if _, err := parsePaymentIntermediaries([]byte(data)); err == nil {
			t.Errorf("%s: parsed without an error", name)
		}
	}
}

func TestTheEmbeddedPaymentIntermediariesParse(t *testing.T) {
	parsed, err := parsePaymentIntermediaries(paymentIntermediariesData)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Processors) == 0 || len(parsed.GatewayWebsites) == 0 {
		t.Fatalf("parsed = %+v, want processors and gateway websites", parsed)
	}
}

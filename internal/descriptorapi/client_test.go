package descriptorapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestEnrichRespectsTheRemainingQuotaAndValidatesResultOrder(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/usage":
			_, _ = fmt.Fprint(w, `{"usage":{"billable":498,"remaining":8000}}`)
		case "/v1/enrich/batch":
			var batch struct{ Items []Lookup }
			if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
				t.Error(err)
			}
			if len(batch.Items) != 2 || batch.Items[0] != (Lookup{Descriptor: "FIRST", Country: "FR"}) {
				t.Errorf("sent batch %+v, want the first two eligible lookups with country", batch.Items)
			}
			_, _ = fmt.Fprint(w, `{"results":[{"descriptor":"FIRST","merchant":{"name":"First"}},{"descriptor":"THIRD","merchant":{"name":"Wrong"}}]}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	})
	batch, err := client.Enrich(context.Background(), []Lookup{{"FIRST", "FR"}, {"SECOND", "NL"}, {"THIRD", "ES"}})
	if err != nil || batch.Submitted != 2 || len(batch.Results) != 2 || batch.Results[0].Merchant == nil || batch.Results[1].Merchant != nil {
		t.Fatalf("got batch %+v, error %v, want two submissions and one matching result", batch, err)
	}
}

func TestEnrichDoesNotSubmitWhenTheAccountIsOutOfQuota(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" {
			t.Errorf("sent a batch with no remaining quota")
		}
		_, _ = fmt.Fprint(w, `{"usage":{"billable":25,"remaining":0}}`)
	})
	batch, err := client.Enrich(context.Background(), []Lookup{{Descriptor: "FIRST"}})
	if err != nil || batch.Submitted != 0 {
		t.Fatalf("got batch %+v, error %v, want no submissions", batch, err)
	}
}

func TestEnrichDistinguishesRejectedAndPossiblyChargedRequests(t *testing.T) {
	for _, test := range []struct {
		status    int
		submitted int
		failed    bool
	}{
		{http.StatusPaymentRequired, 0, false},
		{http.StatusTooManyRequests, 0, true},
		{http.StatusBadGateway, 1, true},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/usage" {
					_, _ = fmt.Fprint(w, `{"usage":{"billable":0,"remaining":500}}`)
					return
				}
				w.WriteHeader(test.status)
			})
			batch, err := client.Enrich(context.Background(), []Lookup{{Descriptor: "FIRST"}})
			if batch.Submitted != test.submitted || (err != nil) != test.failed {
				t.Fatalf("batch %+v, error %v; want %d submissions and failed=%t", batch, err, test.submitted, test.failed)
			}
		})
	}
}

func testClient(t *testing.T, respond http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake-test-key" {
			t.Error("missing provider authentication")
		}
		respond(w, r)
	}))
	t.Cleanup(server.Close)
	return New(Config{BaseURL: server.URL, Limiter: rate.NewLimiter(rate.Inf, 1)}, "fake-test-key")
}

func TestClientWaitsLongEnoughForABatchOfAILookups(t *testing.T) {
	for name, config := range map[string]Config{"default": DefaultConfig(), "unset": {BaseURL: "http://fake.invalid"}} {
		if timeout := New(config, "fake-test-key").http.Timeout; timeout < 90*time.Second {
			t.Errorf("%s client timeout = %s, want at least 90s", name, timeout)
		}
	}
	if timeout := New(Config{Timeout: time.Second}, "fake-test-key").http.Timeout; timeout != time.Second {
		t.Errorf("configured timeout = %s, want 1s", timeout)
	}
}

func TestResultKeepsTheNormalizedMerchantText(t *testing.T) {
	var result Result
	if err := json.Unmarshal([]byte(`{"descriptor":"PAYPAL *PMNTSBVEATS","normalized":"PMNTSBVEATS"}`), &result); err != nil || result.Normalized != "PMNTSBVEATS" {
		t.Fatalf("result = %+v, %v; want the normalized text", result, err)
	}
}

func TestResultKeepsTheMerchantCategoryAndTheProcessor(t *testing.T) {
	var result Result
	body := `{"descriptor":"PAYPAL *NETFLIX","processor":"PayPal","merchant":{"id":"mer_1","name":"Netflix","website":"netflix.com","category":"subscriptions_and_streaming","subcategory":"video_streaming","mcc":"4899"}}`
	if err := json.Unmarshal([]byte(body), &result); err != nil || result.Merchant == nil {
		t.Fatalf("result = %+v, %v; want a merchant", result, err)
	}
	if result.Merchant.Category != "subscriptions_and_streaming" || result.Merchant.Subcategory != "video_streaming" || result.Merchant.MCC != "4899" || result.Processor != "PayPal" {
		t.Fatalf("result = %+v; want the category, subcategory and processor", result)
	}
}

func TestResultToleratesAMerchantWithoutASubcategory(t *testing.T) {
	var result Result
	if err := json.Unmarshal([]byte(`{"merchant":{"name":"Shop","category":"shopping","subcategory":null}}`), &result); err != nil || result.Merchant.Subcategory != "" {
		t.Fatalf("result = %+v, %v; want an empty subcategory", result, err)
	}
}

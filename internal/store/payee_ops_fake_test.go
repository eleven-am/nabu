package store_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/eleven-am/nabu/internal/descriptorapi"
)

type fakeDescriptor struct {
	config    descriptorapi.Config
	mu        sync.Mutex
	merchants map[string]descriptorapi.Result
	lookups   []descriptorapi.Lookup
	remaining int
	status    int
	failBatch int
	delay     time.Duration
	batches   []int
}

func newFakeDescriptor(t *testing.T, merchants map[string]descriptorapi.Merchant) *fakeDescriptor {
	t.Helper()
	fake := &fakeDescriptor{merchants: map[string]descriptorapi.Result{}, remaining: 500}
	for descriptor, merchant := range merchants {
		fake.answer(descriptor, verifiedResult(merchant))
	}
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	fake.config = descriptorapi.Config{BaseURL: server.URL, Timeout: 5 * time.Second, Limiter: rate.NewLimiter(rate.Inf, 1)}
	return fake
}

func verifiedResult(merchant descriptorapi.Merchant) descriptorapi.Result {
	return descriptorapi.Result{Merchant: &merchant, Kind: "purchase", Confidence: .95, Verified: true}
}

func (f *fakeDescriptor) answer(descriptor string, result descriptorapi.Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result.Descriptor = descriptor
	f.merchants[descriptor] = result
}

func (f *fakeDescriptor) answerEchoing(descriptor, echoed string, result descriptorapi.Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result.Descriptor = echoed
	f.merchants[descriptor] = result
}

func (f *fakeDescriptor) setQuota(remaining, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remaining, f.status = remaining, status
}

func (f *fakeDescriptor) lookupCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.lookups)
}

func (f *fakeDescriptor) lookedUp() []descriptorapi.Lookup {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]descriptorapi.Lookup(nil), f.lookups...)
}

func (f *fakeDescriptor) answerSlowly(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = delay
}

func (f *fakeDescriptor) failBatchWith(batch, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failBatch, f.status = batch, status
}

func (f *fakeDescriptor) batchSizes() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.batches...)
}

func (f *fakeDescriptor) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+descriptorAPIKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/v1/usage":
		f.mu.Lock()
		remaining := f.remaining
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"usage": map[string]int{"billable": 0, "remaining": remaining}})
	case "/v1/enrich/batch":
		f.serveBatch(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeDescriptor) serveBatch(w http.ResponseWriter, r *http.Request) {
	var batch struct{ Items []descriptorapi.Lookup }
	if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status, results, delay := f.recordBatch(batch.Items)
	time.Sleep(delay)
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}

func (f *fakeDescriptor) recordBatch(items []descriptorapi.Lookup) (int, []descriptorapi.Result, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status == http.StatusPaymentRequired {
		return f.status, nil, 0
	}
	f.lookups = append(f.lookups, items...)
	f.batches = append(f.batches, len(items))
	if f.status != 0 && (f.failBatch == 0 || f.failBatch == len(f.batches)) {
		return f.status, nil, f.delay
	}
	results := make([]descriptorapi.Result, len(items))
	for i, item := range items {
		results[i] = descriptorapi.Result{Descriptor: item.Descriptor, Kind: "purchase"}
		if known, found := f.merchants[item.Descriptor]; found {
			results[i] = known
		}
	}
	return 0, results, f.delay
}

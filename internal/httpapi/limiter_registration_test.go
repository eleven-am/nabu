package httpapi_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
)

func newRegistrationFixture(t *testing.T, reached *atomic.Int32) *fixture {
	t.Helper()
	counting := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	return newFixture(t, func(config *httpapi.Config) {
		config.OAuth = []httpapi.Route{
			{Pattern: "POST /oauth/register", Handler: counting, Bucket: httpapi.BucketRegistration},
			{Pattern: "POST /oauth/token", Handler: counting, Bucket: httpapi.BucketOAuth},
		}
	})
}

func TestRegistrationFloodFromOneAddressIsStoppedWellBeforeTheGlobalClientCap(t *testing.T) {
	var reached atomic.Int32
	f := newRegistrationFixture(t, &reached)

	for range 100 {
		f.do(t.Context(), http.MethodPost, "/oauth/register", "", "")
	}

	if got := reached.Load(); got > 10 {
		t.Fatalf("%d registrations from one address reached the handler, want a small burst", got)
	}
}

func TestRegistrationFloodDoesNotThrottleTokenRequests(t *testing.T) {
	var reached atomic.Int32
	f := newRegistrationFixture(t, &reached)
	for range 100 {
		f.do(t.Context(), http.MethodPost, "/oauth/register", "", "")
	}

	if status := f.do(t.Context(), http.MethodPost, "/oauth/token", "", "").Code; status != http.StatusNoContent {
		t.Fatalf("token request status = %d, want 204 while registration is throttled", status)
	}
}

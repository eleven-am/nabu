package httpapi_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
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

func TestAbandonedBankConnectionFreesTheUserToStartAgain(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)

	abandoned := f.completeConnection(bearer(f.jwtFor(alice)), state, "")

	if abandoned.Code != http.StatusBadRequest || !strings.Contains(bodyOf(t, abandoned), "CALLBACK_INCOMPLETE") {
		t.Fatalf("abandoned callback status %d body %s, want 400 CALLBACK_INCOMPLETE", abandoned.Code, bodyOf(t, abandoned))
	}
	_, err := store.Mutate(t.Context(), f.env.Caller(t, alice, store.ScopeReadWrite), store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"})
	if err != nil {
		t.Fatalf("starting again after abandoning the bank: %v", err)
	}
}

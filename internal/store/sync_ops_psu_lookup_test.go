package store_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type catalogueWriteProbe struct {
	mu       sync.Mutex
	lookups  int
	failures []error
}

func probeCatalogueLookups(env *storetest.Env) *catalogueWriteProbe {
	probe := &catalogueWriteProbe{}
	env.BankCatalogue.OnCall(ebfake.ListASPSPs, func() {
		_, err := env.System.SyncRuns.UpdateMany(context.Background(),
			store.SyncRuns.ID.Eq(golem.UUID{}),
			store.SyncRuns.UpdateMany(store.SyncRuns.ErrorCode.Null()),
		)
		probe.mu.Lock()
		defer probe.mu.Unlock()
		probe.lookups++
		if err != nil {
			probe.failures = append(probe.failures, err)
		}
	})
	return probe
}

func (p *catalogueWriteProbe) expectLookupsOutsideTransactions(t *testing.T) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lookups == 0 {
		t.Fatal("no bank catalogue lookup happened, so the probe proves nothing")
	}
	for _, err := range p.failures {
		t.Errorf("a write during the catalogue lookup failed, so a store transaction was open: %v", err)
	}
}

func TestRequestingASyncLooksUpBankRequirementsBeforeItsTransaction(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	bankRequires(env, "Bank", "Psu-Ip-Address")
	probe := probeCatalogueLookups(env)

	fixture.presentRequestRun(t)

	probe.expectLookupsOutsideTransactions(t)
}

func TestSyncAvailabilityLooksUpBankRequirementsBeforeItsTransaction(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	bankRequires(env, "Bank", "Psu-Ip-Address")
	probe := probeCatalogueLookups(env)

	availability, err := store.Query(store.WithPresentUser(context.Background(), browserHeaders()), env.Caller(t, fixture.user, store.ScopeReadWrite), store.SyncAvailability, store.SyncAvailabilityArgs{})
	if err != nil {
		t.Fatalf("availability: %v", err)
	}
	if availability.State != store.SyncAvailable {
		t.Fatalf("availability = %+v, want available", availability)
	}

	probe.expectLookupsOutsideTransactions(t)
}

func TestABanksDailyLimitDoesNotHoldUpAnotherBanksTransientFailure(t *testing.T) {
	env := newSyncEnv(t)
	limited := newSyncFixture(t, env, "alice", "limited-acc")
	env.Clock.Advance(time.Minute)
	failing := limited
	failing.session = addSession(t, env, limited.user, "Flaky Bank", env.Clock.Now().Add(30*24*time.Hour), store.SessionActive)
	failing.accounts = []syncAccount{failing.addAccount(t, "flaky-acc", "EUR")}
	requireSessionsSyncInOrder(t, env, limited.session, failing.session)
	env.Bank.Fail(syncTransactionsPath(limited.accounts[0]), ebfake.Fault{Status: 429, RetryAfter: 8 * time.Hour, Body: bankDailyLimitBody})
	env.Bank.Fail(syncTransactionsPath(failing.accounts[0]), ebfake.Fault{Status: 503})
	run := limited.requestRun(t)

	outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4))

	if outcome.Resolution != queue.ResolutionRetry || outcome.Delay >= time.Hour {
		t.Fatalf("delivery returned %+v, want the short transient retry rather than the daily-limit wait", outcome)
	}
	kinds := map[string]bool{}
	for _, failure := range logRecords(t, env, "sync account failed") {
		kinds[fmt.Sprint(failure["failure"])] = true
	}
	if !kinds["bank_daily_limit"] || !kinds["transient"] {
		t.Fatalf("logged failures %v, want the limited bank recorded as bank_daily_limit and the other as transient", kinds)
	}
}

func TestEveryLoggedBankResponseHidesTheUsersHeaders(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	echoed := `{"code":403,"error":"ACCESS_DENIED","detail":"refused ` + browserAddress + ` using ` + browserAgent + `"}`
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 403, Body: echoed})
	run := fixture.presentRequestRun(t)

	_ = deliverSync(t, env, run)

	failures := logRecords(t, env, "sync account failed")
	if len(failures) != 1 || !strings.Contains(fmt.Sprint(failures[0]["bank_response"]), "ACCESS_DENIED") {
		t.Fatalf("logged %v, want one failure carrying the bank's response", failures)
	}
	if logs := env.Logs.String(); strings.Contains(logs, browserAddress) || strings.Contains(logs, browserAgent) {
		t.Fatalf("the log carries the user's headers: %s", logs)
	}
}

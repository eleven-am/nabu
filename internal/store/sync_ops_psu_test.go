package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	browserAddress     = "1.1.1.1"
	browserAgent       = "Mozilla/5.0 PsuTest"
	bankDailyLimitBody = `{"code":429,"error":"ASPSP_RATE_LIMIT_EXCEEDED"}`
)

func browserHeaders() enablebanking.PSUHeaders {
	return enablebanking.PSUHeaders{
		"Psu-Ip-Address":      browserAddress,
		"Psu-User-Agent":      browserAgent,
		"Psu-Accept-Language": "fr-FR",
	}
}

func bankRequires(env *storetest.Env, bank string, headers ...string) {
	env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: bank, Country: "FR", RequiredPSUHeaders: headers})
}

func (f syncFixture) presentRequestRun(t *testing.T) syncRunState {
	t.Helper()
	ctx := store.WithPresentUser(context.Background(), browserHeaders())
	row, err := store.Mutate(ctx, f.env.Caller(t, f.user, store.ScopeReadWrite), store.RequestSync, store.RequestSyncArgs{})
	if err != nil {
		t.Fatalf("request a present sync: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	return readSyncRun(t, f.env, id)
}

func psuHeadersSent(requests []ebfake.Request) []string {
	var sent []string
	for _, request := range requests {
		for name := range request.Header {
			if strings.HasPrefix(name, "Psu-") {
				sent = append(sent, name+": "+request.Header.Get(name))
			}
		}
	}
	return sent
}

func dataRequests(env *storetest.Env) []ebfake.Request {
	return append(env.Bank.Requests(ebfake.GetTransactions), env.Bank.Requests(ebfake.GetBalances)...)
}

func requestsFor(requests []ebfake.Request, account syncAccount) []ebfake.Request {
	var matching []ebfake.Request
	for _, request := range requests {
		if strings.HasPrefix(request.Path, "/accounts/"+account.uid+"/") {
			matching = append(matching, request)
		}
	}
	return matching
}

func runKeepsPSUHeaders(t *testing.T, env *storetest.Env, id golem.UUID) bool {
	t.Helper()
	row, err := env.System.SyncRuns.FindUnique(context.Background(), store.SyncRuns.ByID.Value(id), store.SyncRuns.Select(store.SyncRuns.PSUHeaders))
	if err != nil {
		t.Fatalf("read sync run: %v", err)
	}
	_, kept := golem.Value(row, store.SyncRuns.PSUHeaders).Get()
	return kept
}

func TestAPresentManualSyncSendsTheCompletePsuSetForFreeAndAScheduledSyncSendsNone(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address", "Psu-User-Agent")

	if err := deliverSync(t, env, fixture.presentRequestRun(t)); err != nil {
		t.Fatalf("manual delivery: %v", err)
	}

	for _, request := range dataRequests(env) {
		for name, value := range browserHeaders() {
			if got := request.Header.Get(name); got != value {
				t.Errorf("%s sent %s = %q, want %q", request.Path, name, got, value)
			}
		}
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 0 {
		t.Fatalf("a present fetch spent %d background accesses, want none", used)
	}

	scheduled := newSyncFixture(t, env, "bob", "acc-2")
	scheduled.bankHolds(syncEntries("s", 1), syncBalance("closingBooked", "1.00", "EUR"))
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	if err := deliverSync(t, env, syncRunsOf(t, env, scheduled.user)[0]); err != nil {
		t.Fatalf("scheduled delivery: %v", err)
	}
	if fetched := requestsFor(dataRequests(env), scheduled.accounts[0]); len(fetched) != 2 || len(psuHeadersSent(fetched)) != 0 {
		t.Fatalf("the scheduled sync fetched %d times with user headers %v, want fetches with none", len(fetched), psuHeadersSent(fetched))
	}
	if used := unattendedAccessesOf(t, env, scheduled.session); used != 1 {
		t.Fatalf("a scheduled fetch spent %d background accesses, want 1", used)
	}
}

func TestAManualSyncToABankRequiringAHeaderNabuLacksSendsNoneAndIsCharged(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address", "Psu-Geo-Location")
	run := fixture.presentRequestRun(t)
	if runKeepsPSUHeaders(t, env, run.id) {
		t.Fatal("the run keeps user headers no session can use")
	}

	if err := deliverSync(t, env, run); err != nil {
		t.Fatalf("manual delivery: %v", err)
	}

	if got := env.Bank.Calls(ebfake.GetTransactions); got != 1 {
		t.Fatalf("bank saw %d transaction fetches, want the background fetch", got)
	}
	if sent := psuHeadersSent(dataRequests(env)); len(sent) != 0 {
		t.Fatalf("an incomplete set was sent: %v, want no user header at all", sent)
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 1 {
		t.Fatalf("the background fetch spent %d accesses, want 1", used)
	}
}

func TestAfterFourChargedFetchesAChargedManualFetchIsRefusedWhileAPresentOneStillWorks(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: time.Hour, ManualCooldown: time.Minute, UnattendedPerDay: 4, ConsentWarnWindow: 72 * time.Hour,
	}))
	lacking := newSyncFixture(t, env, "alice", "lacking-acc")
	env.Clock.Advance(time.Minute)
	covered := lacking
	covered.session = addSession(t, env, lacking.user, "Open Bank", env.Clock.Now().Add(30*24*time.Hour), store.SessionActive)
	covered.accounts = []syncAccount{covered.addAccount(t, "covered-acc", "EUR")}
	lacking.bankHolds(syncEntries("l", 1), syncBalance("closingBooked", "1.00", "EUR"))
	covered.bankHolds(syncEntries("c", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.BankCatalogue.SetASPSPs("FR",
		enablebanking.ASPSPEntry{Name: "Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Geo-Location"}},
		enablebanking.ASPSPEntry{Name: "Open Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Ip-Address"}},
	)
	for range 4 {
		env.Clock.Advance(env.Deps.Policy.Interval)
		run := awaitNewSyncRun(t, env, lacking.user, scheduledSyncs(env))
		if err := deliverAndDequeueSync(t, env, run); err != nil {
			t.Fatalf("scheduled delivery: %v", err)
		}
	}
	if used := unattendedAccessesOf(t, env, lacking.session); used != 4 {
		t.Fatalf("four background fetches spent %d accesses, want 4", used)
	}
	transactionsBefore := env.Bank.Calls(ebfake.GetTransactions)
	env.Clock.Advance(env.Deps.Policy.ManualCooldown)

	run := lacking.presentRequestRun(t)
	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "partial" {
		t.Fatalf("manual delivery returned %+v, want completed as partial", outcome)
	}
	state := readSyncRun(t, env, run.id)
	if state.status != store.SyncPartial || state.errorCode != "budget_exhausted" || state.synced != 1 {
		t.Fatalf("run ended %s/%q synced=%d, want partial/budget_exhausted with the present session synced", state.status, state.errorCode, state.synced)
	}
	fetched := env.Bank.Requests(ebfake.GetTransactions)[transactionsBefore:]
	if len(fetched) != 1 || fetched[0].Path != syncTransactionsPath(covered.accounts[0]) || fetched[0].Header.Get("Psu-Ip-Address") != browserAddress {
		t.Fatalf("manual run fetched %v, want only the covered account, sent as present", fetched)
	}
	if used := unattendedAccessesOf(t, env, lacking.session); used != 4 {
		t.Fatalf("the refused session spent %d accesses, want the budget left at 4", used)
	}
}

func TestSyncAvailabilityReportsTheDailyLimitOnlyToACallerThatCannotFetchAsPresent(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	bankRequires(env, "Bank", "Psu-Ip-Address")
	spendUnattendedBudget(t, env, fixture.session)
	caller := env.Caller(t, fixture.user, store.ScopeReadWrite)

	background, err := store.Query(context.Background(), caller, store.SyncAvailability, store.SyncAvailabilityArgs{})
	if err != nil {
		t.Fatalf("availability: %v", err)
	}
	tomorrow := time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC)
	if background.State != store.SyncDailyLimitReached || background.AvailableAt == nil || !background.AvailableAt.Equal(tomorrow) {
		t.Fatalf("background availability = %+v, want daily_limit_reached until %s", background, tomorrow)
	}
	_, err = store.Mutate(context.Background(), caller, store.RequestSync, store.RequestSyncArgs{})
	if got := syncRefusalReason(t, err); got != "DAILY_LIMIT_REACHED" {
		t.Fatalf("background request refused with %q, want DAILY_LIMIT_REACHED", got)
	}

	present, err := store.Query(store.WithPresentUser(context.Background(), browserHeaders()), caller, store.SyncAvailability, store.SyncAvailabilityArgs{})
	if err != nil {
		t.Fatalf("present availability: %v", err)
	}
	if present.State != store.SyncAvailable {
		t.Fatalf("present availability = %+v, want available", present)
	}
}

func TestTheBanksDailyLimitIsRetriedAfterItsRetryAfterAndNamedOnTheRun(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 429, RetryAfter: 8 * time.Hour, Body: bankDailyLimitBody, Times: 1})
	run := fixture.presentRequestRun(t)

	outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4))

	if outcome.Resolution != queue.ResolutionRetry || outcome.Delay != 8*time.Hour {
		t.Fatalf("the bank's daily limit produced %+v, want a retry after the bank's 8h", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncRunning || state.errorCode != "bank_daily_limit" {
		t.Fatalf("waiting run is %s/%q, want running/bank_daily_limit", state.status, state.errorCode)
	}

	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 429, RetryAfter: 50 * time.Minute, Body: bankDailyLimitBody})
	if outcome := queue.Classify(deliverSyncAttempt(t, env, run, 2, 2)); outcome.Delay != 6*time.Hour {
		t.Fatalf("the bank's daily limit asking for 50m produced %+v, want at least the 6h wait Enable Banking advises", outcome)
	}
	err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.MarkSyncFailed(context.Background(), tx, queue.Failure[store.SyncPayload]{ID: queue.JobID(run.jobID), Code: queue.FailureAttemptsExhausted})
	})
	if err != nil {
		t.Fatalf("mark the exhausted run failed: %v", err)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "bank_daily_limit" {
		t.Fatalf("exhausted run ended %s/%q, want failed/bank_daily_limit", state.status, state.errorCode)
	}
	if runKeepsPSUHeaders(t, env, run.id) {
		t.Fatal("the failed run still keeps the user's headers")
	}
}

func TestPsuDetailsAreClearedWhenARunEndsAndNeverLogged(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-ok", "acc-bad")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[1]), ebfake.Fault{Status: 403, Body: `{"error":"ACCESS_DENIED"}`})
	run := fixture.presentRequestRun(t)
	if !runKeepsPSUHeaders(t, env, run.id) {
		t.Fatal("the queued manual run does not keep the user's headers it needs")
	}

	if err := deliverSync(t, env, run); queue.Classify(err).Code != "partial" {
		t.Fatalf("delivery returned %v, want a partial run", err)
	}

	if runKeepsPSUHeaders(t, env, run.id) {
		t.Fatal("the finished run still keeps the user's headers")
	}
	logs := env.Logs.String()
	if !strings.Contains(logs, "sync account failed") {
		t.Fatalf("the run logged nothing, so the log check proves nothing: %s", logs)
	}
	for _, secret := range []string{browserAddress, browserAgent, "fr-FR"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the log carries the user's %q: %s", secret, logs)
		}
	}
}

func TestABankRefusingTheUserHeadersAsIncompleteFailsThatAccountWithoutLoggingTheHeaders(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	echoed := `{"code":422,"error":"PSU_HEADER_NOT_PROVIDED","detail":"got Psu-Ip-Address ` + browserAddress + ` and Psu-User-Agent ` + browserAgent + `"}`
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 422, Body: echoed})
	run := fixture.presentRequestRun(t)

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "psu_headers_incomplete" {
		t.Fatalf("delivery returned %+v, want completed with psu_headers_incomplete and no retry", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "psu_headers_incomplete" {
		t.Fatalf("run ended %s/%q, want failed/psu_headers_incomplete", state.status, state.errorCode)
	}
	failures := logRecords(t, env, "sync account failed")
	if len(failures) != 1 || failures[0]["failure"] != "psu_headers_incomplete" || !strings.Contains(fmt.Sprint(failures[0]["bank_response"]), "PSU_HEADER_NOT_PROVIDED") {
		t.Fatalf("logged %v, want one psu_headers_incomplete failure naming the bank's code", failures)
	}
	if logs := env.Logs.String(); strings.Contains(logs, browserAddress) || strings.Contains(logs, browserAgent) {
		t.Fatalf("the log carries the user's headers: %s", logs)
	}
}

func TestABankNeedingAHeaderTheBrowserCannotSendHasNoPresentFetchOnceItsBudgetIsSpent(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	bankRequires(env, "Bank", "Psu-Ip-Address", "Psu-Geo-Location")
	spendUnattendedBudget(t, env, fixture.session)
	present := store.WithPresentUser(context.Background(), browserHeaders())
	caller := env.Caller(t, fixture.user, store.ScopeReadWrite)

	availability, err := store.Query(present, caller, store.SyncAvailability, store.SyncAvailabilityArgs{})
	if err != nil {
		t.Fatalf("availability: %v", err)
	}
	if availability.State != store.SyncDailyLimitReached {
		t.Fatalf("availability = %+v, want daily_limit_reached", availability)
	}
	_, err = store.Mutate(present, caller, store.RequestSync, store.RequestSyncArgs{})
	if got := syncRefusalReason(t, err); got != "DAILY_LIMIT_REACHED" {
		t.Fatalf("present request refused with %q, want DAILY_LIMIT_REACHED", got)
	}
	if runs := syncRunsOf(t, env, fixture.user); len(runs) != 0 {
		t.Fatalf("the refused request left %d runs, which would start a cooldown", len(runs))
	}
}

func TestABanksDailyLimitStopsOnlyThatBankAndTheRunEndsPartial(t *testing.T) {
	env := newSyncEnv(t)
	limited := newSyncFixture(t, env, "alice", "limited-acc")
	env.Clock.Advance(time.Minute)
	open := limited
	open.session = addSession(t, env, limited.user, "Open Bank", env.Clock.Now().Add(30*24*time.Hour), store.SessionActive)
	open.accounts = []syncAccount{open.addAccount(t, "open-acc", "EUR")}
	limited.bankHolds(syncEntries("l", 1), syncBalance("closingBooked", "1.00", "EUR"))
	open.bankHolds(syncEntries("o", 1), syncBalance("closingBooked", "1.00", "EUR"))
	requireSessionsSyncInOrder(t, env, limited.session, open.session)
	env.Bank.Fail(syncTransactionsPath(limited.accounts[0]), ebfake.Fault{Status: 429, Body: bankDailyLimitBody})
	run := limited.requestRun(t)

	outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4))

	if outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "partial" {
		t.Fatalf("delivery returned %+v, want completed as partial in the same attempt", outcome)
	}
	state := readSyncRun(t, env, run.id)
	if state.status != store.SyncPartial || state.errorCode != "bank_daily_limit" || state.synced != 1 || state.failed != 1 {
		t.Fatalf("run ended %s/%q synced=%d failed=%d, want partial/bank_daily_limit with one synced and one failed", state.status, state.errorCode, state.synced, state.failed)
	}
	if got := syncRecordCount(t, env, open.accounts[0]); got != 1 {
		t.Fatalf("the other bank saved %d lines, want 1", got)
	}
}

func TestARetriedPresentRunFetchesInTheBackgroundAndIsCharged(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 400, Body: bankSideError, Times: 1})
	run := fixture.presentRequestRun(t)

	if outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4)); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("first attempt returned %+v, want a retry", outcome)
	}
	if runKeepsPSUHeaders(t, env, run.id) {
		t.Fatal("the run still keeps the user's headers after deciding to retry")
	}
	fetchedBefore := env.Bank.Calls(ebfake.GetTransactions)
	if err := deliverSyncAttempt(t, env, run, 2, 4); err != nil {
		t.Fatalf("second attempt: %v", err)
	}

	retried := append(env.Bank.Requests(ebfake.GetTransactions)[fetchedBefore:], env.Bank.Requests(ebfake.GetBalances)...)
	if len(retried) != 2 || len(psuHeadersSent(retried)) != 0 {
		t.Fatalf("the retry fetched %d times with user headers %v, want background fetches with none", len(retried), psuHeadersSent(retried))
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 1 {
		t.Fatalf("the background retry spent %d accesses, want 1", used)
	}
}

func TestAClickJoiningAQueuedScheduledRunMakesItPresent(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	scheduled := syncRunsOf(t, env, fixture.user)[0]

	joined := fixture.presentRequestRun(t)

	if joined.id != scheduled.id || !runKeepsPSUHeaders(t, env, joined.id) {
		t.Fatalf("the click joined run %s (scheduled %s) keeping headers=%v, want the queued run made present", joined.id, scheduled.id, runKeepsPSUHeaders(t, env, joined.id))
	}
	if err := deliverSync(t, env, joined); err != nil {
		t.Fatalf("delivery: %v", err)
	}
	for _, request := range dataRequests(env) {
		if got := request.Header.Get("Psu-Ip-Address"); got != browserAddress {
			t.Errorf("%s sent Psu-Ip-Address %q, want %q", request.Path, got, browserAddress)
		}
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 0 {
		t.Fatalf("the joined present run spent %d accesses, want none", used)
	}
}

func TestAClickAfterARunStartedLeavesItInTheBackground(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank", "Psu-Ip-Address")
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 400, Body: bankSideError, Times: 1})
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	scheduled := syncRunsOf(t, env, fixture.user)[0]
	if outcome := queue.Classify(deliverSyncAttempt(t, env, scheduled, 1, 4)); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("first attempt returned %+v, want a retry", outcome)
	}

	joined := fixture.presentRequestRun(t)

	if joined.id != scheduled.id || runKeepsPSUHeaders(t, env, joined.id) {
		t.Fatalf("the click on a started run joined %s keeping headers=%v, want the started run left in the background", joined.id, runKeepsPSUHeaders(t, env, joined.id))
	}
	if err := deliverSyncAttempt(t, env, scheduled, 2, 4); err != nil {
		t.Fatalf("second attempt: %v", err)
	}
	if sent := psuHeadersSent(dataRequests(env)); len(sent) != 0 {
		t.Fatalf("the started run sent user headers %v, want none", sent)
	}
}

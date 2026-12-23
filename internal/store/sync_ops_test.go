package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const syncSettleTimeout = 2 * time.Minute

type syncAccount struct {
	id  golem.UUID
	uid string
}

type syncFixture struct {
	env      *storetest.Env
	user     storetest.TestUser
	session  golem.UUID
	accounts []syncAccount
}

func newSyncEnv(t *testing.T, options ...storetest.Option) *storetest.Env {
	t.Helper()
	return storetest.New(t, options...)
}

func newSyncFixture(t *testing.T, env *storetest.Env, username string, accountUIDs ...string) syncFixture {
	t.Helper()
	ctx := context.Background()
	user := env.AddUser(t, username, store.RoleMember)
	env.ConfigureBanking(t)
	sessionRow, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(user.ID),
		store.BankSessions.ExternalSessionID.Create("session-"+username),
		store.BankSessions.AspspName.Create("Bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(30*24*time.Hour)),
	), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(sessionRow, store.BankSessions.ID).Get()
	fixture := syncFixture{env: env, user: user, session: sessionID}
	for _, uid := range accountUIDs {
		fixture.accounts = append(fixture.accounts, fixture.addAccount(t, uid, "EUR"))
	}
	return fixture
}

func (f syncFixture) addAccount(t *testing.T, uid, currency string) syncAccount {
	return f.addTypedAccount(t, uid, currency, "CACC")
}

func (f syncFixture) addTypedAccount(t *testing.T, uid, currency, accountType string) syncAccount {
	t.Helper()
	row, err := f.env.System.Accounts.Create(context.Background(), store.Accounts.Create(
		store.Accounts.UserID.Create(f.user.ID),
		store.Accounts.BankSessionID.Create(f.session),
		store.Accounts.AccountKey.Create("key-"+uid),
		store.Accounts.ExternalID.Create(uid),
		store.Accounts.IBAN.Create("FR76"+uid),
		store.Accounts.Name.Create("Account "+uid),
		store.Accounts.Currency.Create(currency),
		store.Accounts.AccountType.Create(accountType),
	), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account %s: %v", uid, err)
	}
	id, _ := golem.Value(row, store.Accounts.ID).Get()
	return syncAccount{id: id, uid: uid}
}

func syncEntry(id, amount, indicator, creditor string) enablebanking.TransactionEntry {
	return enablebanking.TransactionEntry{
		TransactionID:        id,
		BookingDate:          "2026-12-01",
		TransactionAmount:    enablebanking.Amount{Amount: amount, Currency: "EUR"},
		CreditDebitIndicator: indicator,
		BankTransactionCode:  &enablebanking.BankTransactionCode{Code: "CCRD"},
		Creditor:             &enablebanking.Party{Name: creditor},
	}
}

func syncEntries(prefix string, count int) []enablebanking.TransactionEntry {
	entries := make([]enablebanking.TransactionEntry, count)
	for i := range entries {
		entries[i] = syncEntry(fmt.Sprintf("%s-%d", prefix, i), "12.50", "DBIT", "Shop")
	}
	return entries
}

func syncBalance(balanceType, amount, currency string) enablebanking.BalanceEntry {
	return enablebanking.BalanceEntry{
		BalanceType:   balanceType,
		BalanceAmount: enablebanking.Amount{Amount: amount, Currency: currency},
	}
}

func (f syncFixture) bankHolds(entries []enablebanking.TransactionEntry, balances ...enablebanking.BalanceEntry) {
	for _, account := range f.accounts {
		f.bankHoldsFor(account, entries, balances...)
	}
}

func (f syncFixture) bankHoldsFor(account syncAccount, entries []enablebanking.TransactionEntry, balances ...enablebanking.BalanceEntry) {
	f.env.Bank.SetTransactions(account.uid, ebfake.TransactionPage{Transactions: entries})
	f.env.Bank.SetBalances(account.uid, balances...)
}

func (f syncFixture) request(t *testing.T) (golem.Row[store.SyncRun], error) {
	t.Helper()
	return store.Mutate(context.Background(), f.env.Caller(t, f.user, store.ScopeReadWrite), store.RequestSync, store.RequestSyncArgs{})
}

func (f syncFixture) requestRun(t *testing.T) syncRunState {
	t.Helper()
	row, err := f.request(t)
	if err != nil {
		t.Fatalf("request sync: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	return readSyncRun(t, f.env, id)
}

type syncRunState struct {
	id        golem.UUID
	trigger   store.SyncTrigger
	status    store.SyncStatus
	synced    int32
	failed    int32
	ingested  int32
	skipped   int32
	errorCode string
	finished  bool
	jobID     string
}

func readSyncRun(t *testing.T, env *storetest.Env, id golem.UUID) syncRunState {
	t.Helper()
	row, err := env.System.SyncRuns.FindUnique(context.Background(), store.SyncRuns.ByID.Value(id), store.SyncRuns.Select(
		store.SyncRuns.JobID, store.SyncRuns.Trigger, store.SyncRuns.Status, store.SyncRuns.FinishedAt, store.SyncRuns.AccountsSynced,
		store.SyncRuns.AccountsFailed, store.SyncRuns.TransactionsIngested, store.SyncRuns.EntriesSkipped, store.SyncRuns.ErrorCode,
	))
	if err != nil {
		t.Fatalf("read sync run: %v", err)
	}
	state := syncRunState{id: id}
	state.jobID, _ = golem.Value(row, store.SyncRuns.JobID).Get()
	state.trigger, _ = golem.Value(row, store.SyncRuns.Trigger).Get()
	state.status, _ = golem.Value(row, store.SyncRuns.Status).Get()
	state.synced, _ = golem.Value(row, store.SyncRuns.AccountsSynced).Get()
	state.failed, _ = golem.Value(row, store.SyncRuns.AccountsFailed).Get()
	state.ingested, _ = golem.Value(row, store.SyncRuns.TransactionsIngested).Get()
	state.skipped, _ = golem.Value(row, store.SyncRuns.EntriesSkipped).Get()
	state.errorCode, _ = golem.Value(row, store.SyncRuns.ErrorCode).Get()
	_, state.finished = golem.Value(row, store.SyncRuns.FinishedAt).Get()
	return state
}

func syncRunsOf(t *testing.T, env *storetest.Env, user storetest.TestUser) []syncRunState {
	t.Helper()
	rows, err := env.System.SyncRuns.FindMany(context.Background(),
		store.SyncRuns.Where(store.SyncRuns.UserID.Eq(user.ID)),
		store.SyncRuns.OrderBy(store.SyncRuns.RequestedAt.Asc()),
		store.SyncRuns.Select(store.SyncRuns.ID),
	)
	if err != nil {
		t.Fatalf("list sync runs: %v", err)
	}
	runs := make([]syncRunState, 0, len(rows))
	for _, row := range rows {
		id, _ := golem.Value(row, store.SyncRuns.ID).Get()
		runs = append(runs, readSyncRun(t, env, id))
	}
	return runs
}

func awaitSyncRun(t *testing.T, env *storetest.Env, id golem.UUID) syncRunState {
	t.Helper()
	deadline := time.Now().Add(syncSettleTimeout)
	for {
		state := readSyncRun(t, env, id)
		if state.finished {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("sync run still %s after %s", state.status, syncSettleTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func awaitNewSyncRun(t *testing.T, env *storetest.Env, user storetest.TestUser, start func() error) syncRunState {
	t.Helper()
	before := len(syncRunsOf(t, env, user))
	deadline := time.Now().Add(syncSettleTimeout)
	for {
		if err := start(); err != nil {
			t.Fatalf("start a sync run: %v", err)
		}
		if runs := syncRunsOf(t, env, user); len(runs) > before {
			return runs[len(runs)-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("no new sync run was created within %s", syncSettleTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func scheduledSyncs(env *storetest.Env) func() error {
	return func() error { return store.EnqueueDueSyncs(context.Background(), env.System, env.Deps) }
}

func (f syncFixture) manualSync(t *testing.T) func() error {
	return func() error {
		_, err := f.request(t)
		return err
	}
}

func deliverSync(t *testing.T, env *storetest.Env, run syncRunState) error {
	t.Helper()
	return store.RunSync(context.Background(), env.System, env.Deps, queue.Job[store.SyncPayload]{ID: queue.JobID(run.jobID)})
}

func deliverAndDequeueSync(t *testing.T, env *storetest.Env, run syncRunState) error {
	t.Helper()
	delivered := deliverSync(t, env, run)
	dequeued, err := env.App.QueueOperator().Cancel(context.Background(), queue.JobID(run.jobID))
	if err != nil || !dequeued {
		t.Fatalf("take the delivered job %s off the queue: dequeued=%v err=%v", run.jobID, dequeued, err)
	}
	return delivered
}

func syncRefusalReason(t *testing.T, err error) golem.Reason {
	t.Helper()
	var failure *golem.Error
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a golem error", err)
	}
	return failure.Reason
}

func syncRecordCount(t *testing.T, env *storetest.Env, account syncAccount) int64 {
	t.Helper()
	n, err := env.System.Records.Count(context.Background(), store.Records.Where(store.Records.AccountID.Eq(account.id)))
	if err != nil {
		t.Fatalf("count records: %v", err)
	}
	return n
}

func syncBalanceCount(t *testing.T, env *storetest.Env, account syncAccount) int64 {
	t.Helper()
	n, err := env.System.Balances.Count(context.Background(), store.Balances.Where(store.Balances.AccountID.Eq(account.id)))
	if err != nil {
		t.Fatalf("count balances: %v", err)
	}
	return n
}

func syncAccountCurrency(t *testing.T, env *storetest.Env, account syncAccount) string {
	t.Helper()
	row, err := env.System.Accounts.FindUnique(context.Background(), store.Accounts.ByID.Value(account.id), store.Accounts.Select(store.Accounts.Currency))
	if err != nil {
		t.Fatalf("read account: %v", err)
	}
	currency, _ := golem.Value(row, store.Accounts.Currency).Get()
	return currency
}

func syncTransactionsPath(account syncAccount) string {
	return "/accounts/" + account.uid + "/transactions"
}

func TestManualSyncWithAnUnreadableLineIsPartialWithCounts(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1", "acc-2")
	fixture.bankHolds(append(syncEntries("t", 3), enablebanking.TransactionEntry{TransactionID: "bad", CreditDebitIndicator: "XXXX"}),
		syncBalance("closingBooked", "100.50", "EUR"))

	run := fixture.requestRun(t)
	if run.status != store.SyncQueued || run.trigger != store.TriggerManual {
		t.Fatalf("requested run is %s/%s, want queued/manual", run.status, run.trigger)
	}
	env.StartWorker(t)
	done := awaitSyncRun(t, env, run.id)

	if done.status != store.SyncPartial || done.errorCode != "entries_skipped" {
		t.Fatalf("run ended %s with code %q, want partial/entries_skipped because lines are missing", done.status, done.errorCode)
	}
	if done.synced != 2 || done.failed != 0 || done.ingested != 6 || done.skipped != 2 {
		t.Fatalf("counts synced=%d failed=%d ingested=%d skipped=%d, want 2/0/6/2", done.synced, done.failed, done.ingested, done.skipped)
	}
	for _, account := range fixture.accounts {
		if got := syncRecordCount(t, env, account); got != 3 {
			t.Fatalf("account %s stores %d transactions, want 3", account.uid, got)
		}
		if got := syncBalanceCount(t, env, account); got != 1 {
			t.Fatalf("account %s stores %d balances, want 1", account.uid, got)
		}
	}
}

func TestMemberSyncsWithTheAdminsCredential(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 2), syncBalance("closingBooked", "10.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded || done.ingested != 2 {
		t.Fatalf("member run ended %s with %d ingested, want succeeded with 2", done.status, done.ingested)
	}
}

func TestSyncRequestRequiresCredentialsAndActiveSession(t *testing.T) {
	env := newSyncEnv(t)
	bare := env.AddUser(t, "bare", store.RoleMember)
	_, err := store.Mutate(context.Background(), env.Caller(t, bare, store.ScopeReadWrite), store.RequestSync, store.RequestSyncArgs{})
	if got := syncRefusalReason(t, err); got != "NO_CREDENTIALS" {
		t.Fatalf("user without credentials refused with %q, want NO_CREDENTIALS", got)
	}

	fixture := newSyncFixture(t, env, "alice", "acc-1")
	if _, err := env.System.BankSessions.UpdateMany(context.Background(),
		store.BankSessions.UserID.Eq(fixture.user.ID), store.BankSessions.UpdateMany(store.BankSessions.Status.Set(store.SessionExpired))); err != nil {
		t.Fatalf("expire session: %v", err)
	}
	_, err = fixture.request(t)
	if got := syncRefusalReason(t, err); got != "NO_ACTIVE_SESSION" {
		t.Fatalf("user whose only session expired refused with %q, want NO_ACTIVE_SESSION", got)
	}
}

func TestSyncRequestNeedsReadWriteScope(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")

	_, err := store.Mutate(context.Background(), env.Caller(t, fixture.user, store.ScopeRead), store.RequestSync, store.RequestSyncArgs{})

	var failure *golem.Error
	if !errors.As(err, &failure) || failure.Code != golem.CodeForbidden {
		t.Fatalf("read-scope request returned %v, want FORBIDDEN", err)
	}
	if runs := syncRunsOf(t, env, fixture.user); len(runs) != 0 {
		t.Fatalf("refused request left %d runs", len(runs))
	}
}

func TestSyncRequestIsRefusedDuringCooldownAndAllowedAfter(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	_, err := fixture.request(t)
	if got := syncRefusalReason(t, err); got != "SYNC_COOLDOWN" {
		t.Fatalf("request right after a finished run refused with %q, want SYNC_COOLDOWN", got)
	}

	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	second := awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t))
	if len(syncRunsOf(t, env, fixture.user)) != 2 || second.status == "" {
		t.Fatalf("request after the cooldown did not create a second run")
	}
}

func TestConcurrentSyncRequestsShareOneRun(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	const requests = 8
	callers := make([]*store.Caller[store.Principal], requests)
	for i := range callers {
		callers[i] = env.Caller(t, fixture.user, store.ScopeReadWrite)
	}

	ids := make([]golem.UUID, requests)
	errs := make([]error, requests)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			row, err := store.Mutate(context.Background(), callers[i], store.RequestSync, store.RequestSyncArgs{})
			errs[i] = err
			if err == nil {
				ids[i], _ = golem.Value(row, store.SyncRuns.ID).Get()
			}
		}()
	}
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("concurrent request %d failed: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("request %d returned run %s, want the shared run %s", i, ids[i], ids[0])
		}
	}
	if runs := syncRunsOf(t, env, fixture.user); len(runs) != 1 {
		t.Fatalf("%d concurrent requests created %d runs, want 1", requests, len(runs))
	}
}

func TestSchedulerCoalescesWithManualRequest(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	manual := fixture.requestRun(t)

	env.Clock.Advance(env.Deps.Policy.Interval + time.Minute)
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}

	runs := syncRunsOf(t, env, fixture.user)
	if len(runs) != 1 || runs[0].id != manual.id {
		t.Fatalf("scheduler tick over a queued manual run left %d runs, want only the manual one", len(runs))
	}
}

func TestSchedulerEnqueuesOnlyUsersDueByTheirLatestRun(t *testing.T) {
	env := newSyncEnv(t)
	idle := newSyncFixture(t, env, "idle", "acc-idle")
	recent := newSyncFixture(t, env, "recent", "acc-recent")
	noSession := env.AddUser(t, "nosession", store.RoleMember)
	recentRun := recent.requestRun(t)

	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}

	if runs := syncRunsOf(t, env, idle.user); len(runs) != 1 || runs[0].trigger != store.TriggerScheduled {
		t.Fatalf("user with no runs got %+v, want one scheduled run", runs)
	}
	if runs := syncRunsOf(t, env, recent.user); len(runs) != 1 || runs[0].id != recentRun.id {
		t.Fatalf("user with a run inside the interval got %d runs, want only the manual one", len(runs))
	}
	if runs := syncRunsOf(t, env, noSession); len(runs) != 0 {
		t.Fatalf("user without a session got %d runs, want 0", len(runs))
	}

	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("second tick: %v", err)
	}
	if runs := syncRunsOf(t, env, idle.user); len(runs) != 1 {
		t.Fatalf("second tick inside the interval created %d runs, want 1", len(runs))
	}
}

func TestScheduledSyncRecordsEachUsersOwnCounts(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	alice := newSyncFixture(t, env, "alice", "alice-acc")
	bob := newSyncFixture(t, env, "bob", "bob-acc-1", "bob-acc-2")
	alice.bankHolds(syncEntries("a", 2), syncBalance("closingBooked", "10.00", "EUR"))
	bob.bankHolds(syncEntries("b", 5), syncBalance("closingBooked", "20.00", "EUR"))

	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}

	aliceRun := awaitSyncRun(t, env, syncRunsOf(t, env, alice.user)[0].id)
	bobRun := awaitSyncRun(t, env, syncRunsOf(t, env, bob.user)[0].id)
	if aliceRun.synced != 1 || aliceRun.ingested != 2 {
		t.Fatalf("alice run synced=%d ingested=%d, want 1/2", aliceRun.synced, aliceRun.ingested)
	}
	if bobRun.synced != 2 || bobRun.ingested != 10 {
		t.Fatalf("bob run synced=%d ingested=%d, want 2/10", bobRun.synced, bobRun.ingested)
	}
}

func TestSyncAllAccountsFailingEndsFailedWithCode(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1", "acc-2")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	for _, account := range fixture.accounts {
		env.Bank.Fail(syncTransactionsPath(account), ebfake.Fault{Status: 403, Body: "denied"})
	}

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncFailed || done.errorCode != "bank_access_denied" {
		t.Fatalf("run ended %s/%q, want failed/bank_access_denied", done.status, done.errorCode)
	}
	if done.synced != 0 || done.failed != 2 {
		t.Fatalf("counts synced=%d failed=%d, want 0/2", done.synced, done.failed)
	}
}

func TestSyncSomeAccountsFailingIsPartial(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-ok", "acc-bad")
	fixture.bankHolds(syncEntries("t", 2), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[1]), ebfake.Fault{Status: 403, Body: "denied"})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncPartial {
		t.Fatalf("run ended %s, want partial", done.status)
	}
	if done.synced != 1 || done.failed != 1 || done.ingested != 2 {
		t.Fatalf("counts synced=%d failed=%d ingested=%d, want 1/1/2", done.synced, done.failed, done.ingested)
	}
}

func TestSyncRetriesExhaustedMarksRunFailed(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 503, Body: "down"})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncFailed || done.errorCode != "attempts_exhausted" {
		t.Fatalf("run ended %s/%q, want failed/attempts_exhausted", done.status, done.errorCode)
	}
	if got := env.Bank.Calls(ebfake.GetTransactions); got != 4 {
		t.Fatalf("bank saw %d transaction fetches, want one per attempt (4)", got)
	}
}

func TestSyncRateLimitDefersTheJobWithoutFinishingTheRun(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 429, RetryAfter: 42 * time.Second})
	run := fixture.requestRun(t)

	err := deliverSync(t, env, run)

	outcome := queue.Classify(err)
	if outcome.Resolution != queue.ResolutionRetry || outcome.Delay != 42*time.Second {
		t.Fatalf("429 produced %+v, want retry after 42s", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncRunning || state.finished {
		t.Fatalf("deferred run is %s finished=%v, want running and unfinished", state.status, state.finished)
	}
}

func TestSyncRateLimitWithoutRetryAfterWaitsFifteenMinutes(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 429})

	err := deliverSync(t, env, fixture.requestRun(t))

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionRetry || outcome.Delay != 15*time.Minute {
		t.Fatalf("429 without Retry-After produced %+v, want retry after 15m", outcome)
	}
}

func TestSyncUsesShorterWindowWhenTheBankRejectsTheRange(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 422, Body: periodRefused, Times: 1})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded || done.ingested != 1 {
		t.Fatalf("run ended %s with %d ingested, want succeeded with 1", done.status, done.ingested)
	}
	requests := env.Bank.Requests(ebfake.GetTransactions)
	if len(requests) != 2 {
		t.Fatalf("bank saw %d transaction fetches, want the rejected one and its retry", len(requests))
	}
	first, second := requests[0].Query.Get("date_from"), requests[1].Query.Get("date_from")
	if first >= second {
		t.Fatalf("retry asked from %s after first asking from %s, want a later (shorter) window", second, first)
	}
}

const (
	periodRefused = `{"code":400,"message":"Wrong transactions period requested","error":"WRONG_TRANSACTIONS_PERIOD"}`
	bankSideError = `{"code":400,"message":"Error interacting with ASPSP","error":"ASPSP_ERROR"}`
)

func TestSyncTreatsABankSideErrorAsTransientWithoutAskingForLessHistory(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 400, Body: bankSideError})
	run := fixture.requestRun(t)

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("ASPSP_ERROR produced %+v, want the attempt retried later", outcome)
	}
	if got := requestedWindows(t, env, 0); !slices.Equal(got, []string{daysBefore(env, 730)}) {
		t.Fatalf("sync asked from %v, want only the first window because the bank did not refuse the period", got)
	}
	if state := readSyncRun(t, env, run.id); state.finished {
		t.Fatalf("run was finished as %s/%q although the attempt is retried", state.status, state.errorCode)
	}
}

func requestedWindows(t *testing.T, env *storetest.Env, from int) []string {
	t.Helper()
	var windows []string
	for _, request := range env.Bank.Requests(ebfake.GetTransactions)[from:] {
		windows = append(windows, request.Query.Get("date_from"))
	}
	return windows
}

func daysBefore(env *storetest.Env, days int) string {
	return env.Clock.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format("2006-01-02")
}

func TestFirstSyncOfANewSessionAsksForTheLongestHistoryAndStepsDown(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 400, Body: periodRefused, Times: 2})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded || done.ingested != 1 {
		t.Fatalf("run ended %s with %d ingested, want succeeded with 1", done.status, done.ingested)
	}
	want := []string{daysBefore(env, 730), daysBefore(env, 180), daysBefore(env, 90)}
	if got := requestedWindows(t, env, 0); !slices.Equal(got, want) {
		t.Fatalf("first sync asked from %v, want %v", got, want)
	}
}

func TestLaterSyncsAskFromTheLastBookedLineUntilTheBankIsAuthorisedAgain(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)
	if got := requestedWindows(t, env, 0); !slices.Equal(got, []string{daysBefore(env, 730)}) {
		t.Fatalf("first sync asked from %v, want two years back", got)
	}

	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t)).id)
	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{"2026-11-01"}) {
		t.Fatalf("later sync asked from %v, want thirty days before the last booked line of 2026-12-01", got)
	}

	reauthorised, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(fixture.user.ID), store.BankSessions.ExternalSessionID.Create("session-alice-again"),
		store.BankSessions.AspspName.Create("Bank"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(30*24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(reauthorised, store.BankSessions.ID).Get()
	if _, err := env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(fixture.accounts[0].id),
		store.Accounts.Update(store.Accounts.BankSessionID.Set(sessionID))); err != nil {
		t.Fatalf("repoint account: %v", err)
	}
	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t)).id)
	if got := requestedWindows(t, env, 2); !slices.Equal(got, []string{daysBefore(env, 730)}) {
		t.Fatalf("first sync after authorising again asked from %v, want two years back", got)
	}
}

func bookedOn(entry enablebanking.TransactionEntry, date, status string) enablebanking.TransactionEntry {
	entry.BookingDate = date
	entry.Status = status
	return entry
}

func TestLaterSyncsAskForAtMostHalfAYear(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{bookedOn(syncEntry("old", "5.00", "DBIT", "Shop"), "2025-01-10", "BOOK")},
		syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t)).id)

	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{daysBefore(env, 180)}) {
		t.Fatalf("later sync asked from %v, want half a year back at most", got)
	}
}

func TestLaterSyncsReachBackToTheOldestOpenPendingLine(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{
		bookedOn(syncEntry("booked", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK"),
		bookedOn(syncEntry("held", "80.00", "DBIT", "Hotel"), "2026-10-20", "PDNG"),
	}, syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t)).id)

	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{"2026-10-20"}) {
		t.Fatalf("later sync asked from %v, want the date of the pending line still open", got)
	}
}

func TestSyncIsIdempotentAndNeverDuplicatesTransactions(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 3), syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	env.Clock.Advance(env.Deps.Policy.ManualCooldown + time.Minute)
	fixture.bankHolds(syncEntries("t", 5), syncBalance("closingBooked", "2.00", "EUR"))
	second := awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, fixture.manualSync(t)).id)

	if second.ingested != 2 {
		t.Fatalf("second run ingested %d, want only the 2 new transactions", second.ingested)
	}
	if got := syncRecordCount(t, env, fixture.accounts[0]); got != 5 {
		t.Fatalf("account stores %d transactions, want 5", got)
	}
	if got := syncBalanceCount(t, env, fixture.accounts[0]); got != 1 {
		t.Fatalf("two syncs on one day stored %d balances, want one upserted row", got)
	}
}

func TestScheduledSyncIsDueByTheInjectedClock(t *testing.T) {
	env := storetest.New(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	env.Clock.Advance(env.Deps.Policy.Interval + time.Minute)
	second := awaitNewSyncRun(t, env, fixture.user, scheduledSyncs(env))

	if second.trigger != store.TriggerScheduled {
		t.Fatalf("second run trigger is %s, want scheduled", second.trigger)
	}
}

func TestSyncStoresOneBalancePerTypePerDay(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(nil, syncBalance("closingBooked", "1.00", "EUR"), syncBalance("expected", "2.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	env.Clock.Advance(25 * time.Hour)
	awaitSyncRun(t, env, awaitNewSyncRun(t, env, fixture.user, scheduledSyncs(env)).id)

	if got := syncBalanceCount(t, env, fixture.accounts[0]); got != 4 {
		t.Fatalf("two types over two days stored %d balances, want 4", got)
	}
}

func TestSyncBackfillsMissingAccountCurrencyFromBalances(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice")
	account := fixture.addAccount(t, "acc-nocurrency", "")
	fixture.accounts = append(fixture.accounts, account)
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "GBP"))

	awaitSyncRun(t, env, fixture.requestRun(t).id)

	if got := syncAccountCurrency(t, env, account); got != "GBP" {
		t.Fatalf("account currency is %q after sync, want GBP from its balance", got)
	}
}

func TestSyncKeepsAnExistingAccountCurrency(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "GBP"))

	awaitSyncRun(t, env, fixture.requestRun(t).id)

	if got := syncAccountCurrency(t, env, fixture.accounts[0]); got != "EUR" {
		t.Fatalf("account currency is %q after sync, want the existing EUR kept", got)
	}
}

func TestSyncAccountWhoseEntriesAllFailToMapCountsAsFailed(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{{TransactionID: "x", CreditDebitIndicator: "??"}})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncFailed || done.errorCode != "bank_error" || done.failed != 1 || done.skipped != 1 {
		t.Fatalf("run ended %s/%q failed=%d skipped=%d, want failed/bank_error with 1 failed and 1 skipped", done.status, done.errorCode, done.failed, done.skipped)
	}
	if got := syncRecordCount(t, env, fixture.accounts[0]); got != 0 {
		t.Fatalf("unmappable entry was stored (%d rows)", got)
	}
}

func TestSyncAccountWhoseLinesAllFailToMapCountsAsFailedEvenWithABalance(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{{TransactionID: "x", CreditDebitIndicator: "??"}}, syncBalance("closingBooked", "1.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncFailed || done.errorCode != "bank_error" || done.synced != 0 || done.failed != 1 {
		t.Fatalf("run ended %s/%q synced=%d failed=%d, want failed/bank_error with the account failed", done.status, done.errorCode, done.synced, done.failed)
	}
}

func TestSyncThatFailsAfterSavingLinesStillGroupsThem(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "first-acc")
	limited := fixture
	limited.session = addSyncSession(t, env, fixture, "limited")
	limitedAccount := limited.addAccount(t, "limited-acc", "EUR")
	fixture.bankHolds(syncEntries("f", 2), syncBalance("closingBooked", "1.00", "EUR"))
	fixture.bankHoldsFor(limitedAccount, syncEntries("l", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(limitedAccount), ebfake.Fault{Status: 429})
	run := fixture.requestRun(t)
	if outcome := queue.Classify(deliverSync(t, env, run)); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("rate-limited attempt produced %+v, want a retry", outcome)
	}
	if got := syncRecordCount(t, env, fixture.accounts[0]); got != 2 {
		t.Fatalf("first session saved %d lines before the rate limit, want 2", got)
	}

	if err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.MarkSyncFailed(context.Background(), tx, queue.Failure[store.SyncPayload]{ID: queue.JobID(run.jobID), Code: "attempts_exhausted"})
	}); err != nil {
		t.Fatalf("mark sync failed: %v", err)
	}
	env.StartWorker(t)

	awaitGroupedLines(t, env, fixture.accounts[0], 2)
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "attempts_exhausted" {
		t.Fatalf("run ended %s/%q, want failed/attempts_exhausted", state.status, state.errorCode)
	}
}

func awaitGroupedLines(t *testing.T, env *storetest.Env, account syncAccount, want int64) {
	t.Helper()
	deadline := time.Now().Add(syncSettleTimeout)
	for {
		grouped, err := env.System.Records.Count(context.Background(),
			store.Records.Where(store.Records.AccountID.Eq(account.id).And(store.Records.EventID.IsNotNull())))
		if err != nil {
			t.Fatalf("count grouped lines: %v", err)
		}
		if grouped == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d lines of %s are grouped into events after %s, want %d", grouped, account.uid, syncSettleTimeout, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSyncWritesLargeFetchesInChunks(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1201), syncBalance("closingBooked", "1.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded || done.ingested != 1201 {
		t.Fatalf("run ended %s with %d ingested, want succeeded with 1201", done.status, done.ingested)
	}
	if got := syncRecordCount(t, env, fixture.accounts[0]); got != 1201 {
		t.Fatalf("account stores %d transactions, want 1201", got)
	}
}

func TestSyncWithoutCredentialsEndsFailedWithCredentialsInvalid(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	run := fixture.requestRun(t)
	if _, err := env.System.BankingCredentials.DeleteMany(context.Background(), golem.All[store.BankingCredential]()); err != nil {
		t.Fatalf("delete credentials: %v", err)
	}

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "credentials_invalid" {
		t.Fatalf("handler returned %+v, want completed with credentials_invalid", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "credentials_invalid" {
		t.Fatalf("run ended %s/%q, want failed/credentials_invalid", state.status, state.errorCode)
	}
}

func TestRedeliveredJobForAFinishedRunDoesNothing(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	run := fixture.requestRun(t)
	if err := deliverSync(t, env, run); err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	calls := env.Bank.Calls(ebfake.GetTransactions)

	if err := deliverSync(t, env, run); err != nil {
		t.Fatalf("redelivery: %v", err)
	}

	if got := env.Bank.Calls(ebfake.GetTransactions); got != calls {
		t.Fatalf("redelivery fetched again (%d calls, was %d)", got, calls)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncSucceeded || state.ingested != 1 {
		t.Fatalf("redelivery changed the run to %s with %d ingested", state.status, state.ingested)
	}
}

func deliverSyncAttempt(t *testing.T, env *storetest.Env, run syncRunState, attempt, maxAttempts int) error {
	t.Helper()
	return store.RunSync(context.Background(), env.System, env.Deps,
		queue.Job[store.SyncPayload]{ID: queue.JobID(run.jobID), Attempt: attempt, MaxAttempts: maxAttempts})
}

func unattendedAccessesOf(t *testing.T, env *storetest.Env, sessionID golem.UUID) int32 {
	t.Helper()
	row, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(sessionID),
		store.BankSessions.Select(store.BankSessions.UnattendedAccessCount))
	if err != nil {
		t.Fatalf("read unattended accesses: %v", err)
	}
	used, _ := golem.Value(row, store.BankSessions.UnattendedAccessCount).Get()
	return used
}

func TestEveryRetriedScheduledAttemptThatCalledTheBankKeepsItsCharge(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: 6 * time.Hour, ManualCooldown: 15 * time.Minute, UnattendedPerDay: 4, ConsentWarnWindow: 72 * time.Hour,
	}))
	alice := newSyncFixture(t, env, "alice", "alice-acc")
	bob := newSyncFixture(t, env, "bob", "bob-acc")
	alice.bankHolds(syncEntries("a", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bob.bankHolds(syncEntries("b", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(alice.accounts[0]), ebfake.Fault{Status: 400, Body: bankSideError})
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	aliceRun := syncRunsOf(t, env, alice.user)[0]
	bobRun := syncRunsOf(t, env, bob.user)[0]

	const attempts = 4
	for attempt := 1; attempt <= attempts; attempt++ {
		if outcome := queue.Classify(deliverSyncAttempt(t, env, aliceRun, attempt, attempts)); outcome.Resolution != queue.ResolutionRetry {
			t.Fatalf("attempt %d on a failing bank returned %+v, want retry", attempt, outcome)
		}
	}

	if got := env.Bank.Calls(ebfake.GetTransactions); got != attempts {
		t.Fatalf("bank saw %d fetches, want one per attempt (%d)", got, attempts)
	}
	if used := unattendedAccessesOf(t, env, alice.session); used != attempts {
		t.Fatalf("alice's session spent %d unattended accesses, want one for each of the %d attempts that called the bank", used, attempts)
	}
	if err := deliverSync(t, env, bobRun); err != nil {
		t.Fatalf("bob delivery: %v", err)
	}
	if state := readSyncRun(t, env, bobRun.id); state.status != store.SyncSucceeded || unattendedAccessesOf(t, env, bob.session) != 1 {
		t.Fatalf("bob run ended %s, want succeeded on bob's own budget", state.status)
	}
}

func TestARateLimitedRetryRefundsOnlySessionsThatNeverReachedTheBank(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: 6 * time.Hour, ManualCooldown: 15 * time.Minute, UnattendedPerDay: 2, ConsentWarnWindow: 72 * time.Hour,
	}))
	idle := newSyncFixture(t, env, "alice")
	env.Clock.Advance(time.Minute)
	busy := idle
	busy.session = addSession(t, env, idle.user, "Second", env.Clock.Now().Add(30*24*time.Hour), store.SessionActive)
	first, second := busy.addAccount(t, "busy-1", "EUR"), busy.addAccount(t, "busy-2", "EUR")
	if second.id.String() < first.id.String() {
		first, second = second, first
	}
	busy.accounts = []syncAccount{first, second}
	busy.bankHolds(syncEntries("b", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(second), ebfake.Fault{Status: 429, RetryAfter: time.Minute})
	requireSessionsSyncInOrder(t, env, idle.session, busy.session)
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	run := syncRunsOf(t, env, idle.user)[0]

	if outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4)); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("rate limited attempt returned %+v, want retry", outcome)
	}

	if got := env.Bank.Calls(ebfake.GetTransactions); got != 2 {
		t.Fatalf("bank saw %d fetches, want the first account fetched before the second was rate limited", got)
	}
	if used := unattendedAccessesOf(t, env, busy.session); used != 1 {
		t.Fatalf("the session that called the bank spent %d unattended accesses, want its charge kept", used)
	}
	if used := unattendedAccessesOf(t, env, idle.session); used != 0 {
		t.Fatalf("the session that never reached the bank spent %d unattended accesses, want it refunded", used)
	}
}

func requireSessionsSyncInOrder(t *testing.T, env *storetest.Env, earlier, later golem.UUID) {
	t.Helper()
	created := func(id golem.UUID) time.Time {
		row, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(id), store.BankSessions.Select(store.BankSessions.CreatedAt))
		if err != nil {
			t.Fatalf("read session: %v", err)
		}
		at, _ := golem.Value(row, store.BankSessions.CreatedAt).Get()
		return at
	}
	if !created(earlier).Before(created(later)) {
		t.Fatalf("sessions were created at the same instant, so the sync order this test relies on is not fixed")
	}
}

func TestAnExhaustedUnattendedBudgetSkipsTheSessionWithoutReachingTheBank(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: 6 * time.Hour, ManualCooldown: 15 * time.Minute, UnattendedPerDay: 1, ConsentWarnWindow: 72 * time.Hour,
	}))
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("a", 1), syncBalance("closingBooked", "1.00", "EUR"))
	spendUnattendedBudget(t, env, fixture.session)
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	run := syncRunsOf(t, env, fixture.user)[0]

	outcome := queue.Classify(deliverSyncAttempt(t, env, run, 1, 4))

	if outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "budget_exhausted" {
		t.Fatalf("attempt returned %+v, want completed with budget_exhausted", outcome)
	}
	if got := env.Bank.Calls(ebfake.GetTransactions); got != 0 {
		t.Fatalf("bank saw %d fetches, want none for an exhausted budget", got)
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 1 {
		t.Fatalf("session spent %d unattended accesses, want the exhausted budget left at 1", used)
	}
}

func TestAManualSyncRequestedWithoutTheUserPresentSpendsABackgroundAccess(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	bankRequires(env, "Bank")

	if err := deliverSync(t, env, fixture.requestRun(t)); err != nil {
		t.Fatalf("manual delivery: %v", err)
	}

	if sent := psuHeadersSent(dataRequests(env)); len(sent) != 0 {
		t.Fatalf("a request without a present user sent %v, want no user header", sent)
	}
	if used := unattendedAccessesOf(t, env, fixture.session); used != 1 {
		t.Fatalf("the background manual fetch spent %d accesses, want 1", used)
	}
}

func TestSyncSkipsExpiredSessionsAndFailsWhenNoneRemain(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	run := fixture.requestRun(t)
	env.Clock.Advance(31 * 24 * time.Hour)

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Code != "no_active_session" {
		t.Fatalf("handler returned %+v, want completed with no_active_session", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "no_active_session" {
		t.Fatalf("run ended %s/%q, want failed/no_active_session", state.status, state.errorCode)
	}
	if got := env.Bank.Calls(ebfake.GetTransactions); got != 0 {
		t.Fatalf("bank was called %d times for an expired session", got)
	}
}

func TestSyncDoesNotRetryAnUnclassifiedBankError(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[0]), ebfake.Fault{Status: 404, Body: "gone"})
	run := fixture.requestRun(t)

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "bank_error" {
		t.Fatalf("handler returned %+v, want completed with bank_error and no retry", outcome)
	}
}

func TestSyncWithUnparseableKeyEndsFailedWithCredentialsInvalid(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	run := fixture.requestRun(t)
	sealed, err := env.Deps.SealBankKey([]byte("not a private key"))
	if err != nil {
		t.Fatalf("seal key: %v", err)
	}
	if _, err := env.System.BankingCredentials.UpdateMany(context.Background(),
		golem.All[store.BankingCredential](),
		store.BankingCredentials.UpdateMany(store.BankingCredentials.SealedPrivateKey.Set(sealed)),
	); err != nil {
		t.Fatalf("replace key: %v", err)
	}

	err = deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "credentials_invalid" {
		t.Fatalf("handler returned %+v, want completed with credentials_invalid", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.status != store.SyncFailed || state.errorCode != "credentials_invalid" {
		t.Fatalf("run ended %s/%q, want failed/credentials_invalid", state.status, state.errorCode)
	}
}

func TestSyncWhoseKeyCannotBeOpenedIsRetriedNotMarkedCredentialsInvalid(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	run := fixture.requestRun(t)
	otherSealer, err := secrets.NewSealer([]byte("fedcba9876543210fedcba9876543210"))
	if err != nil {
		t.Fatalf("create sealer: %v", err)
	}
	deps := env.Deps
	deps.Sealer = otherSealer

	err = store.RunSync(context.Background(), env.System, deps, queue.Job[store.SyncPayload]{ID: queue.JobID(run.jobID)})

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("handler returned %+v, want a retry because the failure is not the user's credential", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.finished {
		t.Fatalf("run was finished as %s/%q although the attempt can still be retried", state.status, state.errorCode)
	}
}

func TestScheduledSyncThatSkippedASessionForBudgetIsPartialWithBudgetCode(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: 6 * time.Hour, ManualCooldown: 15 * time.Minute, UnattendedPerDay: 1, ConsentWarnWindow: 72 * time.Hour,
	}))
	fixture := newSyncFixture(t, env, "alice", "first-acc")
	secondSession := addSyncSession(t, env, fixture, "second")
	second := fixture
	second.session = secondSession
	secondAccount := second.addAccount(t, "second-acc", "EUR")
	fixture.bankHolds(syncEntries("f", 1), syncBalance("closingBooked", "1.00", "EUR"))
	fixture.bankHoldsFor(secondAccount, syncEntries("s", 1), syncBalance("closingBooked", "1.00", "EUR"))
	spendUnattendedBudget(t, env, secondSession)
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	run := syncRunsOf(t, env, fixture.user)[0]

	err := deliverSync(t, env, run)

	if outcome := queue.Classify(err); outcome.Resolution != queue.ResolutionSucceeded || outcome.Code != "partial" {
		t.Fatalf("handler returned %+v, want completed with partial", outcome)
	}
	state := readSyncRun(t, env, run.id)
	if state.status != store.SyncPartial || state.errorCode != "budget_exhausted" || state.synced != 1 || state.failed != 0 {
		t.Fatalf("run ended %s/%q synced=%d failed=%d, want partial/budget_exhausted with one synced account", state.status, state.errorCode, state.synced, state.failed)
	}
}

func addSyncSession(t *testing.T, env *storetest.Env, fixture syncFixture, externalID string) golem.UUID {
	t.Helper()
	row, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(fixture.user.ID),
		store.BankSessions.ExternalSessionID.Create(externalID),
		store.BankSessions.AspspName.Create("Bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(30*24*time.Hour)),
	), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session %s: %v", externalID, err)
	}
	id, _ := golem.Value(row, store.BankSessions.ID).Get()
	return id
}

func spendUnattendedBudget(t *testing.T, env *storetest.Env, sessionID golem.UUID) {
	t.Helper()
	today, err := env.Deps.ApplicationToday()
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	if _, err := env.System.BankSessions.Update(context.Background(), store.BankSessions.ByID.Value(sessionID), store.BankSessions.Update(
		store.BankSessions.UnattendedAccessDay.Set(today),
		store.BankSessions.UnattendedAccessCount.Set(int32(env.Deps.Policy.UnattendedPerDay)),
	)); err != nil {
		t.Fatalf("spend budget: %v", err)
	}
}

func pendingWithoutBookingDate(id, transactionDate string) enablebanking.TransactionEntry {
	entry := syncEntry(id, "80.00", "DBIT", "Hotel")
	entry.BookingDate = ""
	entry.TransactionDate = transactionDate
	entry.Status = "PDNG"
	return entry
}

func lineIsGone(t *testing.T, env *storetest.Env, account syncAccount, transactionID string) bool {
	t.Helper()
	row, found, err := env.System.Records.FindFirst(context.Background(),
		store.Records.Where(store.Records.AccountID.Eq(account.id).And(store.Records.TransactionID.Eq(transactionID))),
		store.Records.Select(store.Records.GoneAt))
	if err != nil || !found {
		t.Fatalf("find line %s: found=%v err=%v", transactionID, found, err)
	}
	_, gone := golem.Value(row, store.Records.GoneAt).Get()
	return gone
}

func (f syncFixture) syncAgain(t *testing.T) syncRunState {
	t.Helper()
	f.env.Clock.Advance(f.env.Deps.Policy.ManualCooldown + time.Minute)
	return awaitSyncRun(t, f.env, awaitNewSyncRun(t, f.env, f.user, f.manualSync(t)).id)
}

func TestLaterSyncsReachBackFarEnoughForALineBookedLateUnderAnOlderDate(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{bookedOn(syncEntry("shop", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK")},
		syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)
	lateForeignCardLine := "2026-11-25"

	fixture.syncAgain(t)

	if got := requestedWindows(t, env, 1); len(got) != 1 || got[0] > lateForeignCardLine {
		t.Fatalf("later sync asked from %v, want a window reaching the line booked late under %s", got, lateForeignCardLine)
	}
}

func TestAFutureDatedBookedLineDoesNotShrinkTheWindowBelowThirtyDays(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{bookedOn(syncEntry("standing", "5.00", "DBIT", "Shop"), "2027-01-20", "BOOK")},
		syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	fixture.syncAgain(t)

	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{daysBefore(env, 30)}) {
		t.Fatalf("later sync asked from %v, want at least thirty days back", got)
	}
}

func TestLaterSyncsReachBackToAnOpenPendingLineDatedOnlyByItsTransactionDate(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds([]enablebanking.TransactionEntry{
		bookedOn(syncEntry("booked", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK"),
		pendingWithoutBookingDate("hotel", "2026-10-02"),
	}, syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)

	fixture.syncAgain(t)

	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{"2026-10-02"}) {
		t.Fatalf("later sync asked from %v, want the transaction date of the pre-authorisation still open", got)
	}
}

func TestAPendingLineOlderThanTheRequestedWindowIsNotRetiredWhenTheBankOmitsIt(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	booked := bookedOn(syncEntry("booked", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK")
	fixture.bankHolds([]enablebanking.TransactionEntry{booked, pendingWithoutBookingDate("old-hotel", "2026-05-02"), pendingWithoutBookingDate("new-hotel", "2026-11-20")},
		syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)
	fixture.bankHolds([]enablebanking.TransactionEntry{booked}, syncBalance("closingBooked", "1.00", "EUR"))

	fixture.syncAgain(t)

	if got := requestedWindows(t, env, 1); !slices.Equal(got, []string{daysBefore(env, 180)}) {
		t.Fatalf("later sync asked from %v, want half a year back", got)
	}
	if lineIsGone(t, env, fixture.accounts[0], "old-hotel") {
		t.Fatal("the pending line older than the requested window was retired although the bank was not asked for it")
	}
	if !lineIsGone(t, env, fixture.accounts[0], "new-hotel") {
		t.Fatal("the pending line inside the requested window that the bank no longer returns is still open")
	}
}

func TestAVanishedPendingLineIsRetiredWhenOnlyABookedLineOfTheFetchIsUnreadable(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	booked := bookedOn(syncEntry("booked", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK")
	unreadable := enablebanking.TransactionEntry{TransactionID: "unreadable", Status: "BOOK", CreditDebitIndicator: "XXXX"}
	fixture.bankHolds([]enablebanking.TransactionEntry{booked, pendingWithoutBookingDate("hotel", "2026-11-20")}, syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)
	fixture.bankHolds([]enablebanking.TransactionEntry{booked, unreadable}, syncBalance("closingBooked", "1.00", "EUR"))

	fixture.syncAgain(t)

	if !lineIsGone(t, env, fixture.accounts[0], "hotel") {
		t.Fatal("the vanished pending line stayed open because an unrelated booked line of the fetch was unreadable")
	}
}

func TestAVanishedPendingLineStaysOpenWhenAnUnreadableLineOfTheFetchCouldBePending(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	booked := bookedOn(syncEntry("booked", "5.00", "DBIT", "Shop"), "2026-12-01", "BOOK")
	unreadable := enablebanking.TransactionEntry{TransactionID: "unreadable", Status: "PDNG", CreditDebitIndicator: "XXXX"}
	fixture.bankHolds([]enablebanking.TransactionEntry{booked, pendingWithoutBookingDate("hotel", "2026-11-20")}, syncBalance("closingBooked", "1.00", "EUR"))
	awaitSyncRun(t, env, fixture.requestRun(t).id)
	fixture.bankHolds([]enablebanking.TransactionEntry{booked, unreadable}, syncBalance("closingBooked", "1.00", "EUR"))

	fixture.syncAgain(t)

	if lineIsGone(t, env, fixture.accounts[0], "hotel") {
		t.Fatal("the pending line was retired although an unreadable pending line of the fetch might be its successor")
	}
}

func TestASyncWithFailedAccountsAndUnreadableLinesNamesTheFailureNotTheUnreadableLines(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-ok", "acc-bad")
	fixture.bankHolds(append(syncEntries("t", 1), enablebanking.TransactionEntry{TransactionID: "bad", CreditDebitIndicator: "XXXX"}),
		syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[1]), ebfake.Fault{Status: 403, Body: "denied"})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncPartial || done.errorCode == "entries_skipped" || done.failed != 1 || done.skipped != 1 {
		t.Fatalf("run ended %s/%q failed=%d skipped=%d, want partial with the failed account taking precedence over entries_skipped",
			done.status, done.errorCode, done.failed, done.skipped)
	}
}

func TestAFailedSyncThatOnlyUpdatedLinesStillGroupsThem(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "first-acc")
	held := syncEntry("held", "80.00", "DBIT", "Hotel")
	held.Status = "PDNG"
	if _, err := store.IngestRecords(context.Background(), env.System, fixture.user.ID, fixture.accounts[0].id,
		store.RecordFetch{Records: fetchedRecords(t, held), ObservedAt: env.Clock.Now()}); err != nil {
		t.Fatalf("store the pending line: %v", err)
	}
	limited := fixture
	limited.session = addSyncSession(t, env, fixture, "limited")
	limitedAccount := limited.addAccount(t, "limited-acc", "EUR")
	fixture.bankHolds([]enablebanking.TransactionEntry{syncEntry("held", "80.00", "DBIT", "Hotel")}, syncBalance("closingBooked", "1.00", "EUR"))
	fixture.bankHoldsFor(limitedAccount, syncEntries("l", 1), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(limitedAccount), ebfake.Fault{Status: 429})
	run := fixture.requestRun(t)
	if outcome := queue.Classify(deliverSync(t, env, run)); outcome.Resolution != queue.ResolutionRetry {
		t.Fatalf("rate-limited attempt produced %+v, want a retry", outcome)
	}
	if state := readSyncRun(t, env, run.id); state.ingested != 0 {
		t.Fatalf("attempt inserted %d lines, want the stored line only updated", state.ingested)
	}

	if err := env.System.Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		return store.MarkSyncFailed(context.Background(), tx, queue.Failure[store.SyncPayload]{ID: queue.JobID(run.jobID), Code: "attempts_exhausted"})
	}); err != nil {
		t.Fatalf("mark sync failed: %v", err)
	}
	env.StartWorker(t)

	awaitGroupedLines(t, env, fixture.accounts[0], 1)
}

func TestARateLimitedAccountKeepsTheAccountsAlreadyFetchedAndRetriesOnlyTheRest(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1", "acc-2")
	first, second := fixture.accounts[0], fixture.accounts[1]
	if second.id.String() < first.id.String() {
		first, second = second, first
	}
	fixture.bankHolds(append(syncEntries("t", 2), enablebanking.TransactionEntry{TransactionID: "bad", CreditDebitIndicator: "XXXX"}),
		syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(second), ebfake.Fault{Status: 429, RetryAfter: time.Minute})
	run := fixture.requestRun(t)

	if outcome := queue.Classify(deliverSync(t, env, run)); outcome.Resolution != queue.ResolutionRetry || outcome.Delay != time.Minute {
		t.Fatalf("429 produced %+v, want retry after 1m", outcome)
	}
	if got := syncRecordCount(t, env, first); got != 2 {
		t.Fatalf("the fetched account stores %d lines after the rate limit, want 2", got)
	}

	env.Bank.ClearFault(syncTransactionsPath(second))
	env.Clock.Advance(time.Minute)
	before := len(env.Bank.Requests(ebfake.GetTransactions))
	if err := deliverSync(t, env, run); queue.Classify(err).Resolution == queue.ResolutionRetry {
		t.Fatalf("retried delivery: %v", err)
	}

	retried := env.Bank.Requests(ebfake.GetTransactions)[before:]
	if len(retried) != 1 || retried[0].Path != syncTransactionsPath(second) {
		t.Fatalf("retry requested %+v, want only %s", retried, second.uid)
	}
	done := readSyncRun(t, env, run.id)
	if done.status != store.SyncPartial || done.synced != 2 || done.failed != 0 || done.ingested != 4 || done.skipped != 2 {
		t.Fatalf("run ended %s synced=%d failed=%d ingested=%d skipped=%d, want partial 2/0/4/2",
			done.status, done.synced, done.failed, done.ingested, done.skipped)
	}
}

func TestAnEndedBankSessionIsRevokedAndAsksForAReconnectInsteadOfBeingCalledAgain(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1", "acc-2")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	for _, account := range fixture.accounts {
		env.Bank.Fail(syncTransactionsPath(account), ebfake.Fault{Status: 401, Body: `{"error":"REVOKED_SESSION"}`})
	}
	run := fixture.requestRun(t)

	_ = deliverAndDequeueSync(t, env, run)

	if done := readSyncRun(t, env, run.id); done.status != store.SyncFailed || done.errorCode != "bank_access_denied" || done.failed != 2 {
		t.Fatalf("run ended %s/%q failed=%d, want failed/bank_access_denied/2", done.status, done.errorCode, done.failed)
	}
	if got := env.Bank.Calls(ebfake.GetTransactions); got != 1 {
		t.Fatalf("an ended session was called %d times, want 1", got)
	}
	session, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(fixture.session),
		store.BankSessions.Select(store.BankSessions.Status))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if status, _ := golem.Value(session, store.BankSessions.Status).Get(); status != store.SessionRevoked {
		t.Fatalf("session status = %s, want revoked", status)
	}
	env.Clock.Advance(24 * time.Hour)
	runs := len(syncRunsOf(t, env, fixture.user))
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	if got := len(syncRunsOf(t, env, fixture.user)); got != runs {
		t.Fatalf("a revoked session was scheduled again: %d runs, want %d", got, runs)
	}
	requireAttentionKinds(t, attentionOf(t, env, fixture.user), store.AttentionConsentRevoked, store.AttentionSyncFailed)
}

func TestAPlainUnauthorizedFailsTheRunWithoutRevokingTheSession(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1", "acc-2")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))
	for _, account := range fixture.accounts {
		env.Bank.Fail(syncTransactionsPath(account), ebfake.Fault{Status: 401, Body: `{"error":"UNAUTHORIZED_ACCESS"}`})
	}
	run := fixture.requestRun(t)

	_ = deliverAndDequeueSync(t, env, run)

	if done := readSyncRun(t, env, run.id); done.status != store.SyncFailed || done.errorCode != "bank_access_denied" {
		t.Fatalf("run ended %s/%q, want failed/bank_access_denied", done.status, done.errorCode)
	}
	if got := env.Bank.Calls(ebfake.GetTransactions); got != 2 {
		t.Fatalf("bank saw %d fetches, want both accounts asked", got)
	}
	session, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(fixture.session),
		store.BankSessions.Select(store.BankSessions.Status))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if status, _ := golem.Value(session, store.BankSessions.Status).Get(); status != store.SessionActive {
		t.Fatalf("session status = %s, want active", status)
	}
	requireAttentionKinds(t, attentionOf(t, env, fixture.user), store.AttentionSyncFailed)
}

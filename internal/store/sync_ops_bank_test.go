package store_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (f syncFixture) accountUnder(t *testing.T, session golem.UUID, uid string) syncAccount {
	t.Helper()
	row, err := f.env.System.Accounts.Create(context.Background(), store.Accounts.Create(
		store.Accounts.UserID.Create(f.user.ID),
		store.Accounts.BankSessionID.Create(session),
		store.Accounts.AccountKey.Create("key-"+uid),
		store.Accounts.ExternalID.Create(uid),
		store.Accounts.IBAN.Create("FR76"+uid),
		store.Accounts.Name.Create("Account "+uid),
		store.Accounts.Currency.Create("EUR"),
		store.Accounts.AccountType.Create("CACC"),
	), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account %s: %v", uid, err)
	}
	id, _ := golem.Value(row, store.Accounts.ID).Get()
	return syncAccount{id: id, uid: uid}
}

func (f syncFixture) requestBank(t *testing.T, session golem.UUID) (golem.Row[store.SyncRun], error) {
	t.Helper()
	return store.Mutate(context.Background(), f.env.Caller(t, f.user, store.ScopeReadWrite), store.RequestSync,
		store.RequestSyncArgs{BankSessionID: golem.InputValueOf(session)})
}

func bankAvailabilityOf(t *testing.T, env *storetest.Env, user storetest.TestUser, session golem.UUID) store.SyncAvailabilityResult {
	t.Helper()
	result, err := store.Query(context.Background(), env.Caller(t, user, store.ScopeReadWrite), store.SyncAvailability,
		store.SyncAvailabilityArgs{BankSessionID: golem.InputValueOf(session)})
	if err != nil {
		t.Fatalf("sync availability of %s: %v", session, err)
	}
	return result
}

func TestABankSyncFetchesOnlyThatConnectionsAccounts(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	other := addSyncSession(t, env, fixture, "session-alice-2")
	second := fixture.accountUnder(t, other, "acc-2")
	fixture.bankHoldsFor(fixture.accounts[0], syncEntries("first", 2), syncBalance("closingBooked", "1.00", "EUR"))
	fixture.bankHoldsFor(second, syncEntries("second", 3), syncBalance("closingBooked", "2.00", "EUR"))

	row, err := fixture.requestBank(t, other)
	if err != nil {
		t.Fatalf("request a sync of one bank: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	awaitSyncRun(t, env, id)

	if got := syncRecordCount(t, env, second); got != 3 {
		t.Errorf("the chosen bank's account holds %d lines, want its 3", got)
	}
	if got := syncRecordCount(t, env, fixture.accounts[0]); got != 0 {
		t.Errorf("the other bank's account holds %d lines, want none fetched", got)
	}
	if state := readSyncRun(t, env, id); state.synced != 1 {
		t.Errorf("the bank sync synced %d accounts, want 1", state.synced)
	}
}

func TestTheDailyLimitIsEnforcedPerBank(t *testing.T) {
	env := newSyncEnv(t, storetest.WithSyncPolicy(store.SyncPolicy{
		Interval: 6 * time.Hour, ManualCooldown: 15 * time.Minute, UnattendedPerDay: 1, ConsentWarnWindow: 72 * time.Hour,
	}))
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	other := addSyncSession(t, env, fixture, "session-alice-2")
	fixture.accountUnder(t, other, "acc-2")
	spendUnattendedBudget(t, env, fixture.session)

	if got := bankAvailabilityOf(t, env, fixture.user, fixture.session).State; got != store.SyncDailyLimitReached {
		t.Errorf("the spent bank's availability = %q, want daily_limit_reached", got)
	}
	if got := bankAvailabilityOf(t, env, fixture.user, other).State; got != store.SyncAvailable {
		t.Errorf("the other bank's availability = %q, want available", got)
	}
	if _, err := fixture.requestBank(t, fixture.session); syncRefusalReason(t, err) != "DAILY_LIMIT_REACHED" {
		t.Errorf("syncing the spent bank: error = %v, want DAILY_LIMIT_REACHED", err)
	}
	if _, err := fixture.requestBank(t, other); err != nil {
		t.Errorf("syncing the bank with budget left: %v", err)
	}
}

func TestSyncAvailabilityOfAConnectionThatIsNotTheCallersIsNoActiveSession(t *testing.T) {
	env := newSyncEnv(t)
	alice := newSyncFixture(t, env, "alice", "acc-1")
	bob := newSyncFixture(t, env, "bob", "acc-b")

	if got := bankAvailabilityOf(t, env, alice.user, bob.session).State; got != store.SyncNoActiveSession {
		t.Errorf("availability of bob's bank for alice = %q, want no_active_session", got)
	}
	if _, err := alice.requestBank(t, bob.session); syncRefusalReason(t, err) != "NO_ACTIVE_SESSION" {
		t.Errorf("alice syncing bob's bank: error = %v, want NO_ACTIVE_SESSION", err)
	}
}

func TestAvailabilityAfterABankSyncCoolsDownEveryBankAndReportsOnlyThatBanksLastSync(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	other := addSyncSession(t, env, fixture, "session-alice-2")
	second := fixture.accountUnder(t, other, "acc-2")
	fixture.bankHoldsFor(fixture.accounts[0], syncEntries("first", 1), syncBalance("closingBooked", "1.00", "EUR"))
	fixture.bankHoldsFor(second, syncEntries("second", 1), syncBalance("closingBooked", "2.00", "EUR"))
	row, err := fixture.requestBank(t, other)
	if err != nil {
		t.Fatalf("request a bank sync: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	awaitSyncRun(t, env, id)

	synced := bankAvailabilityOf(t, env, fixture.user, other)
	untouched := bankAvailabilityOf(t, env, fixture.user, fixture.session)

	if synced.State != store.SyncAvailabilityCooldown || synced.LastSyncedAt == nil {
		t.Errorf("the synced bank's availability = %+v, want cooldown with its last sync time", synced)
	}
	if untouched.State != store.SyncAvailabilityCooldown || untouched.LastSyncedAt != nil {
		t.Errorf("the other bank's availability = %+v, want cooldown and never synced", untouched)
	}
}

func TestABankWhoseBalanceFetchKeepsFailingStillCoolsDown(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHoldsFor(fixture.accounts[0], syncEntries("first", 1))
	env.Bank.Fail("/accounts/acc-1/balances", ebfake.Fault{Status: http.StatusBadRequest, Body: "no balances", Times: 100})
	row, err := fixture.requestBank(t, fixture.session)
	if err != nil {
		t.Fatalf("request a bank sync: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	awaitSyncRun(t, env, id)

	availability := bankAvailabilityOf(t, env, fixture.user, fixture.session)
	_, again := fixture.requestBank(t, fixture.session)

	if availability.State != store.SyncAvailabilityCooldown || availability.LastSyncedAt != nil {
		t.Errorf("availability after a bank sync whose balances failed = %+v, want cooldown with no balance fetched", availability)
	}
	if syncRefusalReason(t, again) != "SYNC_COOLDOWN" {
		t.Errorf("requesting the failing bank again: error = %v, want a cooldown refusal", again)
	}
}

func TestABankSyncJoinsAQueuedManualFullSyncInsteadOfQueuingTwice(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	other := addSyncSession(t, env, fixture, "session-alice-2")
	fixture.accountUnder(t, other, "acc-2")
	full := fixture.requestRun(t)

	row, err := fixture.requestBank(t, other)
	if err != nil {
		t.Fatalf("request a bank sync while a manual full sync is queued: %v", err)
	}

	joined, _ := golem.Value(row, store.SyncRuns.ID).Get()
	if runs := syncRunsOf(t, env, fixture.user); joined != full.id || len(runs) != 1 {
		t.Fatalf("bank sync got run %s with %d runs in all, want the queued full run %s and no second run", joined, len(runs), full.id)
	}
}

func TestABankSyncDoesNotJoinAnotherBanksQueuedSync(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	other := addSyncSession(t, env, fixture, "session-alice-2")
	fixture.accountUnder(t, other, "acc-2")
	first, err := fixture.requestBank(t, fixture.session)
	if err != nil {
		t.Fatalf("request a sync of the first bank: %v", err)
	}

	second, err := fixture.requestBank(t, other)
	if err != nil {
		t.Fatalf("request a sync of the second bank: %v", err)
	}

	firstID, _ := golem.Value(first, store.SyncRuns.ID).Get()
	secondID, _ := golem.Value(second, store.SyncRuns.ID).Get()
	if runs := syncRunsOf(t, env, fixture.user); firstID == secondID || len(runs) != 2 {
		t.Fatalf("second bank got run %s beside %s with %d runs, want its own run", secondID, firstID, len(runs))
	}
}

func TestABankSyncIgnoresAQueuedRunWhoseJobWasPruned(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	pruned, err := env.System.SyncRuns.Create(context.Background(), store.SyncRuns.Create(
		store.SyncRuns.UserID.Create(fixture.user.ID),
		store.SyncRuns.JobID.Create("pruned-job"),
		store.SyncRuns.Trigger.Create(store.TriggerManual),
		store.SyncRuns.Status.Create(store.SyncQueued),
		store.SyncRuns.RequestedAt.Create(env.Clock.Now()),
	), store.SyncRuns.Select(store.SyncRuns.ID))
	if err != nil {
		t.Fatalf("create a queued run whose job is gone: %v", err)
	}

	row, err := fixture.requestBank(t, fixture.session)
	if err != nil {
		t.Fatalf("request a bank sync beside a pruned queued run: %v", err)
	}

	prunedID, _ := golem.Value(pruned, store.SyncRuns.ID).Get()
	if runID, ok := golem.Value(row, store.SyncRuns.ID).Get(); !ok || runID == prunedID {
		t.Errorf("the bank sync got run %s, want its own run beside the pruned %s", runID, prunedID)
	}
}

func TestABankJustRefreshedByAFullSyncCoolsDownEvenWithoutBalances(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHoldsFor(fixture.accounts[0], syncEntries("first", 1))
	full := fixture.requestRun(t)
	awaitSyncRun(t, env, full.id)
	run, found, err := env.System.SyncRuns.FindFirst(context.Background(), store.SyncRuns.Where(store.SyncRuns.ID.Eq(full.id)), store.SyncRuns.Select(store.SyncRuns.FinishedAt))
	if err != nil || !found {
		t.Fatalf("read the finished run: found=%t err=%v", found, err)
	}
	finishedAt, _ := golem.Value(run, store.SyncRuns.FinishedAt).Get()

	availability := bankAvailabilityOf(t, env, fixture.user, fixture.session)

	if availability.State != store.SyncAvailabilityCooldown || availability.AvailableAt == nil || !availability.AvailableAt.Equal(finishedAt.Add(env.Deps.Policy.ManualCooldown)) {
		t.Errorf("availability after a full sync that fetched no balance = %+v, want cooldown for the manual cooldown after the run finished at %s", availability, finishedAt)
	}
}

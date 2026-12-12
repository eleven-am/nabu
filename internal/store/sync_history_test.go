package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const syncHistoryQuery = `query SyncHistory($take: Int!, $after: String) { syncHistory(take: $take, after: $after) { items { runs from to run { id } } next } }`

type pastRun struct {
	trigger   store.SyncTrigger
	status    store.SyncStatus
	ingested  int32
	failed    int32
	errorCode string
	ago       time.Duration
}

func scheduledNothingNew(ago time.Duration) pastRun {
	return pastRun{trigger: store.TriggerScheduled, status: store.SyncSucceeded, ago: ago}
}

func seedPastRun(t *testing.T, env *storetest.Env, user storetest.TestUser, run pastRun) golem.UUID {
	t.Helper()
	at := env.Clock.Now().Add(-run.ago)
	finishedAt := store.SyncRuns.FinishedAt.Create(at.Add(time.Minute))
	if run.status == store.SyncQueued || run.status == store.SyncRunning {
		finishedAt = store.SyncRuns.FinishedAt.CreateNull()
	}
	errorCode := store.SyncRuns.ErrorCode.CreateNull()
	if run.errorCode != "" {
		errorCode = store.SyncRuns.ErrorCode.Create(run.errorCode)
	}
	row, err := env.System.SyncRuns.Create(context.Background(), store.SyncRuns.Create(
		store.SyncRuns.UserID.Create(user.ID),
		store.SyncRuns.JobID.Create(fmt.Sprintf("job-%s-%d", user.ID, at.UnixNano())),
		store.SyncRuns.Trigger.Create(run.trigger),
		store.SyncRuns.Status.Create(run.status),
		store.SyncRuns.RequestedAt.Create(at),
		finishedAt,
		store.SyncRuns.TransactionsIngested.Create(run.ingested),
		store.SyncRuns.AccountsFailed.Create(run.failed),
		errorCode,
	), store.SyncRuns.Select(store.SyncRuns.ID))
	require.NoError(t, err)
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	return id
}

type historyEntry struct {
	Runs int32     `json:"runs"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Run  struct {
		ID string `json:"id"`
	} `json:"run"`
}

func syncHistoryOf(t *testing.T, env *storetest.Env, user storetest.TestUser, take int) []historyEntry {
	t.Helper()
	items := everyPageOf(t, env, user, syncHistoryQuery, "syncHistory", map[string]any{"take": take})
	entries := make([]historyEntry, len(items))
	for i, raw := range items {
		require.NoError(t, json.Unmarshal(raw, &entries[i]))
	}
	return entries
}

type entryShape struct {
	newest golem.UUID
	runs   int32
}

func shapesOf(entries []historyEntry) []entryShape {
	shapes := make([]entryShape, len(entries))
	for i, entry := range entries {
		id, _ := golem.ParseUUID(entry.Run.ID)
		shapes[i] = entryShape{newest: id, runs: entry.Runs}
	}
	return shapes
}

func TestSyncHistoryFoldsOnlyScheduledRunsThatFoundNothing(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	hour := time.Hour
	seedPastRun(t, env, alice, scheduledNothingNew(14*hour))
	seedPastRun(t, env, alice, scheduledNothingNew(13*hour))
	oldestFoldNewest := seedPastRun(t, env, alice, scheduledNothingNew(12*hour))
	found := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncSucceeded, ingested: 4, ago: 11 * hour})
	lone := seedPastRun(t, env, alice, scheduledNothingNew(10*hour))
	failed := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncFailed, errorCode: "bank_error", ago: 9 * hour})
	partial := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncPartial, failed: 1, ago: 8 * hour})
	beforeManual := seedPastRun(t, env, alice, scheduledNothingNew(7*hour))
	manual := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerManual, status: store.SyncSucceeded, ago: 6 * hour})
	connection := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerConnection, status: store.SyncSucceeded, ago: 5 * hour})
	seedPastRun(t, env, alice, scheduledNothingNew(4*hour))
	newestFold := seedPastRun(t, env, alice, scheduledNothingNew(3*hour))
	running := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncRunning, ago: 2 * hour})
	queued := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncQueued, ago: hour})
	seedPastRun(t, env, bob, scheduledNothingNew(30*time.Minute))

	entries := syncHistoryOf(t, env, alice, 3)

	require.Equal(t, []entryShape{
		{queued, 1}, {running, 1}, {newestFold, 2}, {connection, 1}, {manual, 1}, {beforeManual, 1},
		{partial, 1}, {failed, 1}, {lone, 1}, {found, 1}, {oldestFoldNewest, 3},
	}, shapesOf(entries))
	oldest := entries[len(entries)-1]
	require.True(t, oldest.From.Equal(env.Clock.Now().Add(-14*hour)), "the fold starts at its earliest run, got %s", oldest.From)
	require.True(t, oldest.To.Equal(env.Clock.Now().Add(-12*hour)), "the fold ends at its latest run, got %s", oldest.To)
}

func TestSyncHistoryKeepsAFoldWholeAcrossPagesAndReadChunks(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	found := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncSucceeded, ingested: 2, ago: 300 * time.Hour})
	var newest golem.UUID
	for i := 250; i > 0; i-- {
		newest = seedPastRun(t, env, alice, scheduledNothingNew(time.Duration(i)*time.Hour))
	}

	entries := syncHistoryOf(t, env, alice, 1)

	require.Equal(t, []entryShape{{newest, 250}, {found, 1}}, shapesOf(entries))
}

func TestPurgingOldSyncRunsKeepsTheLastNinetyDaysAndEachUsersLatestRun(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	day := 24 * time.Hour
	seedPastRun(t, env, alice, scheduledNothingNew(120*day))
	seedPastRun(t, env, alice, scheduledNothingNew(91*day))
	recent := seedPastRun(t, env, alice, scheduledNothingNew(89*day))
	latest := seedPastRun(t, env, alice, scheduledNothingNew(day))
	seedPastRun(t, env, bob, scheduledNothingNew(200*day))
	bobsLatest := seedPastRun(t, env, bob, scheduledNothingNew(100*day))

	require.NoError(t, store.PurgeOldSyncRuns(context.Background(), env.System, env.Deps))

	require.ElementsMatch(t, []golem.UUID{recent, latest}, runIDsOf(t, env, alice))
	require.ElementsMatch(t, []golem.UUID{bobsLatest}, runIDsOf(t, env, bob))
	require.Equal(t, 1, env.Logs.Count(`"msg":"purged old sync runs","deleted":3`), env.Logs.String())
}

func runIDsOf(t *testing.T, env *storetest.Env, user storetest.TestUser) []golem.UUID {
	t.Helper()
	runs := syncRunsOf(t, env, user)
	ids := make([]golem.UUID, len(runs))
	for i, run := range runs {
		ids[i] = run.id
	}
	return ids
}

func TestPurgingOldSyncRunsLeavesUnfinishedRunsAlone(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	day := 24 * time.Hour
	queued := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncQueued, ago: 120 * day})
	running := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerManual, status: store.SyncRunning, ago: 110 * day})
	seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncFailed, errorCode: "bank_error", ago: 100 * day})
	latest := seedPastRun(t, env, alice, scheduledNothingNew(day))

	require.NoError(t, store.PurgeOldSyncRuns(context.Background(), env.System, env.Deps))

	require.ElementsMatch(t, []golem.UUID{queued, running, latest}, runIDsOf(t, env, alice))
}

func TestSyncHistoryKeepsALongQuietStretchWholeWhenItOutrunsThePageBudget(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	older := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncSucceeded, ingested: 1, ago: 400 * time.Hour})
	var newestQuiet golem.UUID
	for i := 300; i > 50; i-- {
		newestQuiet = seedPastRun(t, env, alice, scheduledNothingNew(time.Duration(i)*time.Hour))
	}
	newer := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerManual, status: store.SyncSucceeded, ingested: 3, ago: 10 * time.Hour})

	for _, limits := range []struct{ take, candidates uint32 }{{3, 40}, {1, 25}, {1, 10}, {2, 251}} {
		entries, err := store.EveryPageWithin(context.Background(), env.Caller(t, alice, store.ScopeRead), store.SyncHistory, store.SyncHistoryArgs{}, limits.take, limits.candidates)

		require.NoError(t, err, "take %d within %d candidates", limits.take, limits.candidates)
		shapes := make([]entryShape, len(entries))
		for i, entry := range entries {
			id, _ := golem.Value(entry.Run, store.SyncRuns.ID).Get()
			shapes[i] = entryShape{newest: id, runs: entry.Runs}
		}
		require.Equal(t, []entryShape{{newer, 1}, {newestQuiet, 250}, {older, 1}}, shapes, "take %d within %d candidates", limits.take, limits.candidates)
		require.True(t, entries[1].From.Equal(env.Clock.Now().Add(-300*time.Hour)), "the stretch starts at its earliest run, got %s", entries[1].From)
		require.True(t, entries[1].To.Equal(env.Clock.Now().Add(-51*time.Hour)), "the stretch ends at its newest run, got %s", entries[1].To)
	}
}

func fetchedBalance(t *testing.T, env *storetest.Env, user storetest.TestUser, account syncAccount, ago time.Duration) {
	t.Helper()
	amount, err := golem.ParseDecimal("10.00")
	require.NoError(t, err)
	asOf, err := golem.ParseDate("2026-12-01")
	require.NoError(t, err)
	_, err = env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(user.ID), store.Balances.AccountID.Create(account.id), store.Balances.BalanceType.Create("closingBooked"),
		store.Balances.AsOf.Create(asOf), store.Balances.Amount.Create(amount), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(env.Clock.Now().Add(-ago))))
	require.NoError(t, err)
}

func lastSyncedOf(t *testing.T, env *storetest.Env, user storetest.TestUser, bank *golem.UUID) *time.Time {
	t.Helper()
	variables := map[string]any{}
	if bank != nil {
		variables["bank"] = bank.String()
	}
	response := graphQLResponse(t, env, user, `query Last($bank: UUID) { syncAvailability(bankSessionId: $bank) { lastSyncedAt } }`, variables)
	var decoded struct {
		Data struct {
			SyncAvailability struct {
				LastSyncedAt *time.Time `json:"lastSyncedAt"`
			} `json:"syncAvailability"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(response), &decoded), response)
	require.NotNil(t, decoded.Data.SyncAvailability.LastSyncedAt, response)
	return decoded.Data.SyncAvailability.LastSyncedAt
}

func TestLastSyncedIsTheNewestBalanceFetchOfTheScopeWhateverTheRunsSay(t *testing.T) {
	env := newSyncEnv(t)
	first := newSyncFixture(t, env, "alice", "a1")
	second := first
	session, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(first.user.ID),
		store.BankSessions.ExternalSessionID.Create("session-alice-second"),
		store.BankSessions.AspspName.Create("Other bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(30*24*time.Hour)),
	), store.BankSessions.Select(store.BankSessions.ID))
	require.NoError(t, err)
	second.session, _ = golem.Value(session, store.BankSessions.ID).Get()
	fetchedBalance(t, env, first.user, first.accounts[0], 6*time.Hour)
	fetchedBalance(t, env, first.user, second.addAccount(t, "b1", "EUR"), 4*time.Hour)
	seedPastRun(t, env, first.user, pastRun{trigger: store.TriggerManual, status: store.SyncFailed, errorCode: "bank_error", ago: 3 * time.Hour})
	seedPastRun(t, env, first.user, pastRun{trigger: store.TriggerScheduled, status: store.SyncRunning, ago: 2 * time.Hour})
	seedPastRun(t, env, first.user, pastRun{trigger: store.TriggerManual, status: store.SyncQueued, ago: time.Hour})

	everyBank := lastSyncedOf(t, env, first.user, nil)
	firstBank := lastSyncedOf(t, env, first.user, &first.session)

	require.True(t, everyBank.Equal(env.Clock.Now().Add(-4*time.Hour)), "every bank last synced at %s, want the newest balance fetch", everyBank)
	require.True(t, firstBank.Equal(env.Clock.Now().Add(-6*time.Hour)), "the first bank last synced at %s, want its own balance fetch", firstBank)
}

func TestTheFirstSyncHistoryPageHoldsTheLongestQuietStretchRetentionKeeps(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	older := seedPastRun(t, env, alice, pastRun{trigger: store.TriggerScheduled, status: store.SyncSucceeded, ingested: 1, ago: 2200 * time.Hour})
	var newestQuiet golem.UUID
	for i := 2100; i > 0; i-- {
		newestQuiet = seedPastRun(t, env, alice, scheduledNothingNew(time.Duration(i)*time.Hour))
	}

	response := graphQLResponse(t, env, alice, syncHistoryQuery, map[string]any{"take": 5})

	var decoded struct {
		Data struct {
			SyncHistory struct {
				Items []historyEntry `json:"items"`
				Next  *string        `json:"next"`
			} `json:"syncHistory"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(response), &decoded), response)
	require.Equal(t, []entryShape{{newestQuiet, 2100}, {older, 1}}, shapesOf(decoded.Data.SyncHistory.Items))
	require.Nil(t, decoded.Data.SyncHistory.Next)
}

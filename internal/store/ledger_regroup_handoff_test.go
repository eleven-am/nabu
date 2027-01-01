package store_test

import (
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
	"github.com/ncruces/go-sqlite3"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestSyncFinishesAndQueuesPayeeIdentificationAfterASupersededRegroup(t *testing.T) {
	pause := storetest.NewRegroupPause()
	env := newSyncEnv(t, storetest.WithObserver(pause))
	bank := newSyncFixture(t, env, "alice", "current")
	alice := categoryFixture{env: env, owner: bank.user, accountID: bank.accounts[0].id}
	payment := alice.spend(t, "earlier-payment", "Cinema")
	category := alice.categoryID(t, "Entertainment")
	bank.bankHolds([]enablebanking.TransactionEntry{syncEntry("new-payment", "12.50", "DBIT", "Cinema")},
		syncBalance("closingBooked", "10.00", "EUR"))
	run := bank.requestRun(t)
	job := queue.Job[store.SyncPayload]{ID: queue.JobID(run.jobID)}
	result := make(chan error, 1)
	finished := make(chan struct{})
	pause.Arm()
	defer func() {
		pause.Resume()
		<-finished
	}()
	go func() {
		defer close(finished)
		result <- store.RunSync(t.Context(), env.System, env.Deps, job)
	}()
	pause.Await(t)
	require.NoError(t, alice.assignPayee(t, "cinema", category))
	pause.Resume()

	select {
	case err := <-result:
		require.NoError(t, err, "bank sync must not retry a regroup superseded by a saved correction")
	case <-time.After(regroupJobWait):
		t.Fatal("bank sync did not finish")
	}
	done := readSyncRun(t, env, run.id)
	require.True(t, done.finished)
	require.Equal(t, store.SyncSucceeded, done.status)
	require.EqualValues(t, 1, done.ingested)
	require.Equal(t, "Entertainment/merchant_history", alice.eventLabel(t, payment))

	operator := env.App.QueueOperator()
	for _, jobType := range []string{"ledger.regroup", "payee.identify"} {
		counts, err := operator.CountByState(t.Context(), queue.CountQuery{Types: []string{jobType}})
		require.NoError(t, err)
		require.EqualValues(t, 1, counts.Pending, "pending %s jobs", jobType)
	}
}

func TestAQueuedRegroupSupersededByACategoryAssignmentSucceedsOnItsFirstAttempt(t *testing.T) {
	pause := storetest.NewRegroupPause()
	env := storetest.New(t, storetest.WithObserver(pause))
	alice := newCategoryFixture(t, env, "alice")
	event := alice.spend(t, "payment", "Cinema")
	category := alice.categoryID(t, "Entertainment")
	alice.clearCategoryReason(t, event, alice.categoryID(t, "Travel"))
	pending, err := env.Deps.RegroupJob.New(store.RegroupPayload{UserID: alice.owner.ID.String()})
	require.NoError(t, err)
	jobID, err := env.App.Enqueue(t.Context(), pending)
	require.NoError(t, err)
	pause.Arm()
	defer pause.Resume()
	env.StartWorker(t)
	pause.Await(t)
	require.NoError(t, alice.assignPayee(t, "cinema", category))
	pause.Resume()

	operator := env.App.QueueOperator()
	var status queue.Status
	require.Eventually(t, func() bool {
		status, err = operator.Inspect(t.Context(), jobID)
		return err != nil || status.State != queue.StateLeased
	}, regroupJobWait, 20*time.Millisecond, "the worker did not settle the regroup job")
	require.NoError(t, err)
	require.Equal(t, queue.StateSucceeded, status.State, "a superseded regroup must not consume a retry")
	require.Equal(t, 1, status.Attempt)
	require.Equal(t, "Entertainment/merchant_history", alice.eventLabel(t, event))
}

func TestACommittedRegroupBatchSurvivesSupersessionByACorrection(t *testing.T) {
	pause := storetest.NewRegroupInsertPause()
	env := newSyncEnv(t, storetest.WithObserver(pause))
	ledger := ledgerFixtureIn(t, env, "alice")
	alice := categoryFixture{env: env, owner: ledger.user, accountID: ledger.current.id}
	ensureCategories(t, env, ledger.user)
	category := alice.categoryID(t, "Entertainment")
	ledger.bankSends(t, ledger.current, ledgerLine("payment", "2026-11-01", "10.00", "DBIT", "Cinema", "Cinema"))

	type outcome struct {
		counts store.LedgerRegroup
		err    error
	}
	done := make(chan outcome, 1)
	pause.Arm()
	defer pause.Resume()
	go func() {
		counts, err := store.RegroupLedger(t.Context(), env.System, ledger.user.ID)
		done <- outcome{counts, err}
	}()
	pause.Await(t)
	require.NoError(t, alice.assignPayee(t, "cinema", category))
	pause.Resume()
	result := <-done
	require.NoError(t, result.err)
	require.Equal(t, store.LedgerRegroup{Inserted: 1}, result.counts)

	revision, applied := fixtureRegroupRevisions(t, env, ledger.user.ID)
	require.Equal(t, int64(1), revision)
	require.Zero(t, applied, "superseded plan must leave the new correction pending")
	require.NoError(t, store.RunRegroup(t.Context(), env.System, queue.Job[store.RegroupPayload]{
		Payload: store.RegroupPayload{UserID: ledger.user.ID.String(), Revision: revision},
	}))
	_, applied = fixtureRegroupRevisions(t, env, ledger.user.ID)
	require.Equal(t, revision, applied)
	require.Equal(t, "Entertainment/merchant_history", alice.eventLabel(t, alice.eventOfLine(t, "payment")))
}

func TestRegroupHoldsTheSQLiteWriterAfterReadingTheRevision(t *testing.T) {
	env := newSyncEnv(t)
	alice := newCategoryFixture(t, env, "alice")
	alice.spend(t, "payment", "Cinema")
	require.NoError(t, alice.assignPayee(t, "cinema", alice.categoryID(t, "Entertainment")))
	revision, applied := fixtureRegroupRevisions(t, env, alice.owner.ID)
	require.Positive(t, revision)
	require.Zero(t, applied)

	dsn := url.URL{Scheme: "file", Path: env.DatabasePath, RawQuery: "_pragma=busy_timeout(0)"}
	independent, err := sql.Open("sqlite3", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = independent.Close() })
	connection, err := independent.Conn(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	var contention error
	err = store.RunRegroupBatch(t.Context(), env.System, alice.owner.ID, func(tx *store.SystemTx[store.Principal]) error {
		_, contention = connection.ExecContext(t.Context(), "BEGIN IMMEDIATE")
		if contention == nil {
			_, err := connection.ExecContext(t.Context(), "ROLLBACK")
			return err
		}
		_, err := tx.LedgerRevisions.Update(t.Context(), store.LedgerRevisions.ByID.Value(alice.owner.ID),
			store.LedgerRevisions.Update(store.LedgerRevisions.AppliedRevision.Set(revision)))
		return err
	})
	require.NoError(t, err)
	require.ErrorIs(t, contention, sqlite3.BUSY)
	_, applied = fixtureRegroupRevisions(t, env, alice.owner.ID)
	require.Equal(t, revision, applied)

	_, err = connection.ExecContext(t.Context(), "BEGIN IMMEDIATE")
	require.NoError(t, err)
	_, err = connection.ExecContext(t.Context(), "ROLLBACK")
	require.NoError(t, err)
}

func TestACompletedRegroupCoversAnOlderCorrectionJob(t *testing.T) {
	ledger := newLedgerFixture(t, "alice")
	alice := categoryFixture{env: ledger.env, owner: ledger.user, accountID: ledger.current.id}
	alice.spend(t, "payment", "Cinema")
	require.NoError(t, alice.assignPayee(t, "cinema", alice.categoryID(t, "Entertainment")))
	require.NoError(t, alice.assignPayee(t, "cinema", alice.categoryID(t, "Travel")))
	ledger.regroup(t)
	revision, applied := fixtureRegroupRevisions(t, ledger.env, ledger.user.ID)
	require.Equal(t, int64(2), revision)
	require.Equal(t, revision, applied)

	ledger.bankSends(t, ledger.current, ledgerLine("new-line", "2026-11-02", "15.00", "DBIT", "Museum", "Museum"))
	require.NoError(t, store.RunRegroup(t.Context(), ledger.env.System, queue.Job[store.RegroupPayload]{
		Payload: store.RegroupPayload{UserID: ledger.user.ID.String(), Revision: revision - 1},
	}))
	require.Len(t, ledger.events(t), 1, "an already covered correction must not run a new regroup")
	require.NoError(t, store.RunRegroup(t.Context(), ledger.env.System, queue.Job[store.RegroupPayload]{
		Payload: store.RegroupPayload{UserID: ledger.user.ID.String()},
	}))
	require.Len(t, ledger.events(t), 2, "an unconditional repair still sees new bank lines")
}

func fixtureRegroupRevisions(t *testing.T, env *storetest.Env, userID golem.UUID) (int64, int64) {
	t.Helper()
	row, err := env.System.LedgerRevisions.FindUnique(t.Context(), store.LedgerRevisions.ByID.Value(userID),
		store.LedgerRevisions.Select(store.LedgerRevisions.Revision, store.LedgerRevisions.AppliedRevision))
	require.NoError(t, err)
	revision, ok := golem.Value(row, store.LedgerRevisions.Revision).Get()
	require.True(t, ok)
	applied, ok := golem.Value(row, store.LedgerRevisions.AppliedRevision).Get()
	require.True(t, ok)
	return revision, applied
}

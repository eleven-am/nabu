package store_test

import (
	"testing"
	"time"

	"github.com/eleven-am/golem/go/queue"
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

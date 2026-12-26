package store

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	ledgerPageSize    = 500
	ledgerWriteBatch  = 200
	ledgerDeleteBatch = 100
)

// LedgerRegroup counts what a regroup of the ledger changed: events inserted,
// updated, removed and relinked to other records, and bank lines merged because
// their bank ID moved.
type LedgerRegroup struct {
	Inserted int32
	Updated  int32
	Removed  int32
	Relinked int32
	Merged   int32
}

// Written counts the event writes of the regroup: inserted, updated, removed and
// relinked. Merged is not part of it.
func (r LedgerRegroup) Written() int32 {
	return r.Inserted + r.Updated + r.Removed + r.Relinked
}

// add accumulates the write counts of another regroup. Merged is not added.
func (r *LedgerRegroup) add(other LedgerRegroup) {
	r.Inserted += other.Inserted
	r.Updated += other.Updated
	r.Removed += other.Removed
	r.Relinked += other.Relinked
}

// payeeKeyChanges says whether a regroup carries payee decisions over to payees
// whose key changed.
type payeeKeyChanges int

const (
	leavePayeeKeyChanges payeeKeyChanges = iota
	followPayeeKeyChanges
)

// RegroupLedger recomputes the events of one user's ledger from their bank lines,
// corrections and payee rules, and writes the difference: events inserted,
// updated, removed and relinked. It then reconciles the user's recurring series.
// The system calls it; it is serialised per user within the process, and it does
// not follow payee key changes. It returns the counts of writes and the first
// failure.
func RegroupLedger(ctx context.Context, system System[Principal], userID golem.UUID) (LedgerRegroup, error) {
	return regroupLedger(ctx, system, userID, leavePayeeKeyChanges)
}

// regroupLedger snapshots the ledger, plans and writes the regroup, then
// reconciles recurring series under the user's regroup lock.
func regroupLedger(ctx context.Context, system System[Principal], userID golem.UUID, keyChanges payeeKeyChanges) (LedgerRegroup, error) {
	state := ledgerStateOf(userID)
	state.regroup.Lock()
	defer state.regroup.Unlock()
	writer := state.regroupWriter(system)
	plan, followed, err := prepareRegroup(ctx, system, userID, keyChanges)
	if err != nil {
		return LedgerRegroup{}, err
	}
	followed.log(ctx, userID)
	written, err := plan.write(ctx, writer)
	if err != nil {
		return LedgerRegroup{}, err
	}
	return written, system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		return ReconcileRecurring(ctx, tx, userID)
	}, golem.RetryConflicts(syncConflictRetries))
}

func prepareRegroup(ctx context.Context, system System[Principal], userID golem.UUID, keyChanges payeeKeyChanges) (regroupPlan, payeeKeysFollowed, error) {
	if keyChanges == followPayeeKeyChanges {
		var plan regroupPlan
		var followed payeeKeysFollowed
		err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
			var err error
			plan, followed, err = planRegroupFollowingPayees(ctx, tx, userID)
			return err
		}, golem.RetryConflicts(syncConflictRetries))
		return plan, followed, err
	}
	snapshot, err := readRegroupSnapshot(ctx, system, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	planned, err := snapshot.book.plannedEvents(ledger.Group(snapshot.book.input))
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	return regroupPlan{
		userID: userID, planned: planned,
		assignment: assignStoredEvents(planned, snapshot.stored), links: snapshot.book.links,
	}, payeeKeysFollowed{}, nil
}

type regroupSnapshot struct {
	stored storedEvents
	book   ledgerBook
}

// readRegroupSnapshot releases SQLite's writer transaction before grouping the
// records, so a category assignment can commit while the plan is computed.
func readRegroupSnapshot(ctx context.Context, system System[Principal], userID golem.UUID) (regroupSnapshot, error) {
	var snapshot regroupSnapshot
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		if snapshot.stored, err = storedEventsOf(ctx, tx, userID); err != nil {
			return err
		}
		snapshot.book, err = loadLedgerBook(ctx, tx, userID)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	return snapshot, err
}

// planRegroupFollowingPayees carries decisions over to payees whose keys changed
// before making the final plan. Both passes share the startup repair transaction.
func planRegroupFollowingPayees(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (regroupPlan, payeeKeysFollowed, error) {
	stored, err := storedEventsOf(ctx, tx, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	book, planned, err := plannedLedger(ctx, tx, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	var followed payeeKeysFollowed
	followed.moves, followed.ambiguous = payeeKeyMoves(book, planned, stored)
	if len(followed.moves) > 0 {
		if followed.conflicts, followed.choices, err = followPayeeKeyMoves(ctx, tx, userID, followed.moves); err != nil {
			return regroupPlan{}, payeeKeysFollowed{}, err
		}
		if book, planned, err = plannedLedger(ctx, tx, userID); err != nil {
			return regroupPlan{}, payeeKeysFollowed{}, err
		}
	}
	return regroupPlan{userID: userID, planned: planned, assignment: assignStoredEvents(planned, stored), links: book.links}, followed, nil
}

// plannedLedger loads the user's ledger and groups it into events.
func plannedLedger(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (ledgerBook, []plannedEvent, error) {
	book, err := loadLedgerBook(ctx, tx, userID)
	if err != nil {
		return ledgerBook{}, nil, err
	}
	planned, err := book.plannedEvents(ledger.Group(book.input))
	return book, planned, err
}

// enqueueRegroup queues a regroup job for the user through the transaction, so it
// is queued only if the transaction commits.
func enqueueRegroup(ctx context.Context, tx jobEnqueuer, userID golem.UUID) error {
	deps, err := installed()
	if err != nil {
		return err
	}
	pending, err := deps.RegroupJob.New(RegroupPayload{UserID: userID.String()})
	if err != nil {
		return err
	}
	_, err = tx.Enqueue(ctx, pending)
	return err
}

// reportCommittedRecountFailure logs, when err is not nil, that a change was
// saved but the immediate regroup failed and the queued job will finish it.
func reportCommittedRecountFailure(ctx context.Context, deps Dependencies, operation string, userID golem.UUID, err error) {
	if err == nil {
		return
	}
	deps.Log.WarnContext(ctx, "the change is saved but recounting the ledger failed, the queued job will finish it",
		"operation", operation, "user_id", userID.String(), "error", err.Error())
}

// RunRegroup is the queue handler of the regroup job: it regroups the ledger of
// the user in the payload. An invalid user ID fails terminally, without retries;
// other failures are returned for retry.
func RunRegroup(ctx context.Context, system System[Principal], job queue.Job[RegroupPayload]) error {
	userID, err := golem.ParseUUID(job.Payload.UserID)
	if err != nil {
		return queue.Terminal(fmt.Errorf("regroup payload has an invalid user id: %w", err))
	}
	_, err = RegroupLedger(ctx, system, userID)
	return err
}

var ledgerLocks sync.Map

func ledgerStateOf(userID golem.UUID) *ledgerState {
	if state, ok := ledgerLocks.Load(userID); ok {
		return state.(*ledgerState)
	}
	state, _ := ledgerLocks.LoadOrStore(userID, &ledgerState{})
	return state.(*ledgerState)
}

// lockLedgerOf takes the in-process lock of one user's ledger and returns the
// function that releases it.
func lockLedgerOf(userID golem.UUID) func() {
	mutex := &ledgerStateOf(userID).regroup
	mutex.Lock()
	return mutex.Unlock
}

// RegroupEveryUser repairs the ledger of every user: it merges bank lines stored
// twice under a moved bank ID, merges payees and regroups, following payee key
// changes. The system calls it. A failure for one user is recorded and the
// others still run; it returns the number of users, the combined counts and all
// failures joined.
func RegroupEveryUser(ctx context.Context, system System[Principal]) (int, LedgerRegroup, error) {
	users, err := allUserIDs(ctx, system)
	if err != nil {
		return 0, LedgerRegroup{}, err
	}
	var total LedgerRegroup
	var failures []error
	for _, userID := range users {
		merged, err := mergeRecordsWhoseBankIDMoved(ctx, system, userID)
		if err != nil {
			failures = append(failures, fmt.Errorf("merge the bank lines of user %s stored twice: %w", userID, err))
		}
		total.Merged += merged
		result, err := mergePayeesAndRegroup(ctx, system, userID, followPayeeKeyChanges)
		if err != nil {
			failures = append(failures, fmt.Errorf("regroup the ledger of user %s: %w", userID, err))
			continue
		}
		total.add(result)
	}
	return len(users), total, errors.Join(failures...)
}

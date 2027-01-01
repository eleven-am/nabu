package store

import (
	"context"
	"errors"
	"fmt"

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

type regroupPreparation func(context.Context, System[Principal], golem.UUID) (regroupPlan, error)

// RegroupLedger recomputes the events of one user's ledger from their bank lines,
// corrections and payee rules, and writes the difference: events inserted,
// updated, removed and relinked. It then reconciles the user's recurring series.
// The system calls it; it is serialised per user within the process, and it does
// not follow payee key changes. A newer correction can supersede an in-flight
// plan. In that case the pass returns the counts of its committed batches with
// no error, and the correction's queued regroup reconciles them and finishes
// the remaining work. Other failures are returned.
func RegroupLedger(ctx context.Context, system System[Principal], userID golem.UUID) (LedgerRegroup, error) {
	return regroupLedger(ctx, system, userID, prepareRegroup)
}

// regroupLedger snapshots the ledger, plans and writes the regroup, then
// reconciles recurring series under the user's regroup lock.
func regroupLedger(ctx context.Context, system System[Principal], userID golem.UUID, prepare regroupPreparation) (LedgerRegroup, error) {
	return regroupAtRevision(ctx, system, userID, prepare, 0)
}

// regroupAtRevision serves both the inline and queued paths for a saved correction.
// A completed revision makes the other path a no-op while the regroup mutex is held.
func regroupAtRevision(ctx context.Context, system System[Principal], userID golem.UUID, prepare regroupPreparation, needed int64) (LedgerRegroup, error) {
	unlock := lockLedgerOf(userID)
	defer unlock()
	writer, err := newRegroupWriter(ctx, system, userID)
	if err != nil {
		return LedgerRegroup{}, err
	}
	if needed > 0 && writer.appliedAt >= needed {
		return LedgerRegroup{}, nil
	}
	plan, err := prepare(ctx, system, userID)
	if err != nil {
		return LedgerRegroup{}, err
	}
	written, err := plan.write(ctx, writer)
	if errors.Is(err, errLedgerCorrectionChanged) {
		return written, nil
	}
	if err != nil {
		return LedgerRegroup{}, err
	}
	err = writer.transaction(ctx, func(tx *SystemTx[Principal]) error {
		if err := ReconcileRecurring(ctx, tx, userID); err != nil {
			return err
		}
		if writer.plannedAt == 0 {
			return nil
		}
		_, err := tx.LedgerRevisions.Update(ctx, LedgerRevisions.ByID.Value(userID), LedgerRevisions.Update(LedgerRevisions.AppliedRevision.Set(writer.plannedAt)))
		return err
	})
	if errors.Is(err, errLedgerCorrectionChanged) {
		return written, nil
	}
	return written, err
}

func prepareRegroup(ctx context.Context, system System[Principal], userID golem.UUID) (regroupPlan, error) {
	snapshot, err := readRegroupSnapshot(ctx, system, userID)
	if err != nil {
		return regroupPlan{}, err
	}
	return snapshot.plan(userID)
}

func prepareRegroupFollowingPayees(ctx context.Context, system System[Principal], userID golem.UUID) (regroupPlan, error) {
	var plan regroupPlan
	var followed payeeKeysFollowed
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		plan, followed, err = planRegroupFollowingPayees(ctx, tx, userID)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	if err == nil {
		followed.log(ctx, userID)
	}
	return plan, err
}

type regroupSnapshot struct {
	stored storedEvents
	book   ledgerBook
}

func (snapshot regroupSnapshot) plan(userID golem.UUID) (regroupPlan, error) {
	planned, err := snapshot.book.plannedEvents(ledger.Group(snapshot.book.input))
	if err != nil {
		return regroupPlan{}, err
	}
	return regroupPlan{
		userID: userID, planned: planned,
		assignment: assignStoredEvents(planned, snapshot.stored), links: snapshot.book.links,
	}, nil
}

// readRegroupSnapshot releases SQLite's writer transaction before grouping the
// records, so a correction can commit while the plan is computed.
func readRegroupSnapshot(ctx context.Context, system System[Principal], userID golem.UUID) (regroupSnapshot, error) {
	var snapshot regroupSnapshot
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		snapshot, err = loadRegroupSnapshot(ctx, tx, userID)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	return snapshot, err
}

func loadRegroupSnapshot(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (regroupSnapshot, error) {
	stored, err := storedEventsOf(ctx, tx, userID)
	if err != nil {
		return regroupSnapshot{}, err
	}
	book, err := loadLedgerBook(ctx, tx, userID)
	return regroupSnapshot{stored: stored, book: book}, err
}

// planRegroupFollowingPayees carries decisions over to payees whose keys changed
// before making the final plan. Both passes share the startup repair transaction.
func planRegroupFollowingPayees(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (regroupPlan, payeeKeysFollowed, error) {
	snapshot, err := loadRegroupSnapshot(ctx, tx, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	plan, err := snapshot.plan(userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	var followed payeeKeysFollowed
	followed.moves, followed.ambiguous = payeeKeyMoves(snapshot.book, plan.planned, snapshot.stored)
	if len(followed.moves) == 0 {
		return plan, followed, nil
	}
	if followed.conflicts, followed.choices, err = followPayeeKeyMoves(ctx, tx, userID, followed.moves); err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	if snapshot.book, err = loadLedgerBook(ctx, tx, userID); err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	plan, err = snapshot.plan(userID)
	return plan, followed, err
}

// enqueueRegroup queues a regroup job for the user through the transaction, so it
// is queued only if the transaction commits.
func enqueueRegroup(ctx context.Context, tx jobEnqueuer, userID golem.UUID, revision int64) error {
	deps, err := installed()
	if err != nil {
		return err
	}
	pending, err := deps.RegroupJob.New(RegroupPayload{UserID: userID.String(), Revision: revision})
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
	_, err = regroupAtRevision(ctx, system, userID, prepareRegroup, job.Payload.Revision)
	return err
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
		result, err := mergePayeesAndRegroup(ctx, system, userID, prepareRegroupFollowingPayees)
		if err != nil {
			failures = append(failures, fmt.Errorf("regroup the ledger of user %s: %w", userID, err))
			continue
		}
		total.add(result)
	}
	return len(users), total, errors.Join(failures...)
}

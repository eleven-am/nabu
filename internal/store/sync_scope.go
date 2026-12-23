package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

// syncScope says which bank sessions a sync covers: every bank or one.
type syncScope struct {
	bank    golem.UUID
	oneBank bool
}

var allBanks = syncScope{}

// syncScopeOf reads the scope of a request: one bank when it names a bank
// session, every bank otherwise.
func syncScopeOf(bank golem.InputValue[golem.UUID]) syncScope {
	id, ok := bank.Get()
	return syncScope{bank: id, oneBank: ok}
}

// syncScopeOfPayload reads the scope of a queued sync job. An invalid bank
// session ID is returned as an error.
func syncScopeOfPayload(payload SyncPayload) (syncScope, error) {
	if payload.BankSessionID == "" {
		return allBanks, nil
	}
	id, err := golem.ParseUUID(payload.BankSessionID)
	if err != nil {
		return syncScope{}, err
	}
	return syncScope{bank: id, oneBank: true}, nil
}

func (scope syncScope) payload(userID golem.UUID, trigger SyncTrigger) SyncPayload {
	payload := SyncPayload{UserID: userID.String(), Trigger: trigger}
	if scope.oneBank {
		payload.BankSessionID = scope.bank.String()
	}
	return payload
}

// sessions selects the user's usable bank sessions inside the scope.
func (scope syncScope) sessions(userID golem.UUID, now time.Time) golem.Predicate[BankSession] {
	usable := BankSessions.UserID.Eq(userID).And(usableSession(now))
	if !scope.oneBank {
		return usable
	}
	return usable.And(BankSessions.ID.Eq(scope.bank))
}

// job returns the queue to use: the per-bank sync queue for one bank, the general
// queue for all banks.
func (scope syncScope) job(deps Dependencies) queue.Type[SyncPayload] {
	if scope.oneBank {
		return deps.BankSyncJob
	}
	return deps.SyncJob
}

// dedupeKey returns the key that makes a queued sync of this scope unique per
// user.
func (scope syncScope) dedupeKey(userID golem.UUID) string {
	if !scope.oneBank {
		return syncDedupeKey(userID)
	}
	return syncDedupeKey(userID) + ":" + scope.bank.String()
}

// lastSynced returns when balances of the scope were last fetched, nil when none
// were.
func (scope syncScope) lastSynced(ctx context.Context, tx *CallerTx[Principal]) (*time.Time, error) {
	fetched, held, err := scope.balances(ctx, tx)
	if err != nil || !held {
		return nil, err
	}
	latest, found, err := tx.Balances.FindFirst(ctx,
		Balances.Where(fetched),
		Balances.OrderBy(Balances.FetchedAt.Desc()),
		Balances.Select(Balances.FetchedAt),
	)
	if err != nil || !found {
		return nil, err
	}
	fetchedAt, ok := golem.Value(latest, Balances.FetchedAt).Get()
	if !ok {
		return nil, errIncompleteRow
	}
	return &fetchedAt, nil
}

// balances selects the balances belonging to the scope. The second result is
// false when the scope's bank has no accounts yet.
func (scope syncScope) balances(ctx context.Context, tx *CallerTx[Principal]) (golem.Predicate[Balance], bool, error) {
	var none golem.Predicate[Balance]
	if !scope.oneBank {
		return golem.All[Balance](), true, nil
	}
	accounts, err := tx.Accounts.FindMany(ctx,
		Accounts.Where(Accounts.BankSessionID.Eq(scope.bank)),
		Accounts.OrderBy(Accounts.ID.Asc()),
		Accounts.Take(syncPageSize),
		Accounts.Select(Accounts.ID),
	)
	if err != nil || len(accounts) == 0 {
		return none, false, err
	}
	ids := make([]golem.UUID, 0, len(accounts))
	for _, row := range accounts {
		id, ok := golem.Value(row, Accounts.ID).Get()
		if !ok {
			return none, false, errIncompleteRow
		}
		ids = append(ids, id)
	}
	return Balances.AccountID.In(ids...), true, nil
}

// WatchOwnAvailabilitySyncRuns selects the actor's sync runs, whose change
// invalidates the sync availability.
func WatchOwnAvailabilitySyncRuns(_ context.Context, actor Actor, _ SyncAvailabilityArgs) (golem.Predicate[SyncRun], error) {
	return SyncRuns.UserID.Eq(actor.UserID), nil
}

// WatchOwnAvailabilitySessions selects the actor's bank sessions, whose change
// invalidates the sync availability.
func WatchOwnAvailabilitySessions(_ context.Context, actor Actor, _ SyncAvailabilityArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// WatchOwnAvailabilityBalances selects the actor's balances, whose change
// invalidates the sync availability.
func WatchOwnAvailabilityBalances(_ context.Context, actor Actor, _ SyncAvailabilityArgs) (golem.Predicate[Balance], error) {
	return Balances.UserID.Eq(actor.UserID), nil
}

type syncRunLister interface {
	syncRunStore
	FindMany(ctx context.Context, options ...golem.ReadOption[SyncRun]) ([]golem.Row[SyncRun], error)
}

func queuedFullSync(ctx context.Context, runs syncRunLister, deps Dependencies) (golem.Row[SyncRun], bool, error) {
	jobs, err := boundJobs()
	if err != nil {
		return golem.Row[SyncRun]{}, false, err
	}
	queued, err := runs.FindMany(ctx,
		SyncRuns.Where(SyncRuns.Status.Eq(SyncQueued)),
		SyncRuns.OrderBy(SyncRuns.RequestedAt.Desc()),
		SyncRuns.Take(syncPageSize),
		SyncRuns.Select(SyncRuns.ID, SyncRuns.JobID),
	)
	if err != nil {
		return golem.Row[SyncRun]{}, false, err
	}
	for _, run := range queued {
		jobID, ok := golem.Value(run, SyncRuns.JobID).Get()
		if !ok {
			return golem.Row[SyncRun]{}, false, errIncompleteRow
		}
		status, err := jobs.Inspect(ctx, queue.JobID(jobID))
		if code, coded := queue.CodeOf(err); coded && code == queue.CodeJobNotFound {
			continue
		}
		if err != nil {
			return golem.Row[SyncRun]{}, false, err
		}
		if status.Type == deps.SyncJob.Name() {
			return runs.FindFirst(ctx, SyncRuns.Where(runOfJob(queue.JobID(jobID))), syncRunReturned())
		}
	}
	return golem.Row[SyncRun]{}, false, nil
}

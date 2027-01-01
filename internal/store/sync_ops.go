package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/secrets"
)

// syncConflictRetries bounds retries of a conflicting sync transaction and ingestChunkSize is the
// number of fetched lines stored per transaction. defaultRateLimitDelay is the wait after a rate
// limit that names no delay, and bankDailyLimitDelay the minimum wait after a bank's daily limit.
// The code* values are the error codes recorded on a run that does not fully succeed.
const (
	syncConflictRetries   = 3
	syncDedupePrefix      = "sync:"
	ingestChunkSize       = 500
	syncPageSize          = 500
	defaultRateLimitDelay = 15 * time.Minute
	bankDailyLimitDelay   = 6 * time.Hour
	dateLayout            = "2006-01-02"

	codePartial            = "partial"
	codeEntriesSkipped     = "entries_skipped"
	codeCredentialsInvalid = "credentials_invalid"
	codeBankAccessDenied   = "bank_access_denied"
	codeBankError          = "bank_error"
	codeBudgetExhausted    = "budget_exhausted"
	codeBankDailyLimit     = "bank_daily_limit"
	codePSUIncomplete      = "psu_headers_incomplete"
	codeNoActiveSession    = "no_active_session"
)

// The refusals RequestSync returns when admission is denied, and the errors sync records or
// returns internally. errCredentialsInvalid means the shared banking credentials cannot be used to
// build a bank client; errBudgetSkipped, errBankDailyLimit, errAccountUnmappable and
// errEntriesSkipped describe partial or failed outcomes; errSyncRunMissing is terminal for a job
// without a run row; errSyncRunSuperseded means another handler already finished the run;
// errUnknownDirection and errIncompleteRow report a bank line or stored row that cannot be read.
var (
	refuseNoCredentials   = refusal{"NO_CREDENTIALS", "requestSync", "", "banking credentials are not configured"}.err
	refuseNoActiveSession = refusal{"NO_ACTIVE_SESSION", "requestSync", "", "there is no active bank connection to sync"}.err
	refuseSyncCooldown    = refusal{"SYNC_COOLDOWN", "requestSync", "", "a sync finished recently; try again later"}.err
	refuseDailyLimit      = refusal{"DAILY_LIMIT_REACHED", "requestSync", "", "every bank connection has used today's background fetches; try again tomorrow"}.err

	errCredentialsInvalid = errors.New("banking credentials are invalid")
	errBudgetSkipped      = errors.New("an unattended access budget was exhausted for a session")
	errBankDailyLimit     = errors.New("a bank's daily access limit was reached before any account synced")
	errSyncRunMissing     = errors.New("sync job has no recorded run")
	errSyncRunSuperseded  = errors.New("sync run was finished by another handler")
	errAccountUnmappable  = errors.New("every line or entry of the account failed to map")
	errEntriesSkipped     = errors.New("some bank lines or balances could not be read")
	errUnknownDirection   = errors.New("unknown transaction direction")
	errIncompleteRow      = errors.New("sync row is missing a selected field")
)

// jobEnqueuer is the part of a transaction that queues a background job; both caller and system
// transactions provide it.
type jobEnqueuer interface {
	Enqueue(ctx context.Context, pending queue.Pending) (queue.JobID, error)
}

// syncRunStore is the read-and-create access to sync run rows that enqueueSyncRun needs, satisfied
// by caller and system transactions alike.
type syncRunStore interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[SyncRun]) (golem.Row[SyncRun], bool, error)
	Create(ctx context.Context, input SyncRunCreateInput, projection ...golem.Projection[SyncRun]) (golem.Row[SyncRun], error)
}

// syncRunReturned is the column projection of a sync run exposed to API callers.
func syncRunReturned() golem.Projection[SyncRun] {
	return SyncRuns.Select(
		SyncRuns.ID, SyncRuns.Trigger, SyncRuns.Status, SyncRuns.RequestedAt, SyncRuns.StartedAt, SyncRuns.FinishedAt,
		SyncRuns.AccountsSynced, SyncRuns.AccountsFailed, SyncRuns.TransactionsIngested, SyncRuns.EntriesSkipped, SyncRuns.ErrorCode,
	)
}

// syncDedupeKey is the queue deduplication key that makes one user's all-banks sync a single
// queued job.
func syncDedupeKey(userID golem.UUID) string {
	return syncDedupePrefix + userID.String()
}

// exclusiveKey makes the queue run at most one sync job of a user at a time, whether it covers all
// banks or one.
func (payload SyncPayload) exclusiveKey() string {
	return syncDedupePrefix + payload.UserID
}

// SyncRetry is the retry policy of the sync jobs: the attempts allowed, the time one attempt may
// take, and the backoff between attempts.
type SyncRetry struct {
	Attempts int
	Timeout  time.Duration
	Backoff  queue.Backoff
}

// SyncDefinition builds the queue definition of a sync job type from its retry policy and its
// handler. Jobs of the same user are mutually exclusive. The system registers it for both the all-
// banks and the single-bank job types; the handler is RunSync.
func SyncDefinition(jobType string, retry SyncRetry, handle func(context.Context, queue.Job[SyncPayload]) error) queue.Definition[SyncPayload] {
	return queue.Definition[SyncPayload]{
		Type:        jobType,
		MaxAttempts: retry.Attempts,
		Timeout:     retry.Timeout,
		Backoff:     retry.Backoff,
		Handle:      handle,
		ExclusiveBy: SyncPayload.exclusiveKey,
	}
}

// presentUserKey is the context key under which WithPresentUser carries the user's headers.
type presentUserKey struct{}

// WithPresentUser returns a context that carries the headers (IP address and user agent) of a user
// who is at the keyboard. RequestSync and SyncAvailability read them: a fetch made with headers a
// bank accepts is attended and does not use up the bank's daily allowance of unattended fetches.
// Headers that were not captured have no effect.
func WithPresentUser(ctx context.Context, headers enablebanking.PSUHeaders) context.Context {
	return context.WithValue(ctx, presentUserKey{}, headers)
}

// presentUserOf returns the headers set by WithPresentUser, or empty headers when there are none.
func presentUserOf(ctx context.Context) enablebanking.PSUHeaders {
	headers, _ := ctx.Value(presentUserKey{}).(enablebanking.PSUHeaders)
	return headers
}

// syncAdmission is the verdict on whether a caller may start a sync: its availability state, when
// it next becomes available (cooldown and daily limit only), and the headers the run should use
// when the caller's presence makes it attended.
type syncAdmission struct {
	state       SyncAvailabilityState
	availableAt *time.Time
	psu         enablebanking.PSUHeaders
}

// presence is the caller's captured headers together with what each of the caller's banks requires
// of them. It is empty when the caller is not present or the requirements could not be learned.
type presence struct {
	psu          enablebanking.PSUHeaders
	requirements map[enablebanking.ASPSP]bankPSURequirement
}

// callerPresence reads the caller's headers from ctx and, when they were captured, learns which
// headers each bank of the caller's usable sessions requires. It returns an empty presence when
// headers were not captured or the shared banking credentials are missing or invalid, and an error
// when the credentials, sessions or bank catalogue cannot be read.
func callerPresence(ctx context.Context, deps Dependencies) (presence, error) {
	psu := presentUserOf(ctx)
	if !psu.Captured() {
		return presence{}, nil
	}
	system, err := boundSystem()
	if err != nil {
		return presence{}, err
	}
	credentialRow, err := sharedBankCredential(ctx, system)
	if errors.Is(err, errNoBankCredentials) {
		return presence{}, nil
	}
	if err != nil {
		return presence{}, err
	}
	catalogue, err := validatedBankClient(deps.BankCatalogueClient(credentialRow))
	if errors.Is(err, errCredentialsInvalid) {
		return presence{}, nil
	}
	if err != nil {
		return presence{}, err
	}
	sessions, err := usableSessionsOf(ctx, system.BankSessions, allBanks.sessions(golem.ActorFrom[Actor](ctx).UserID, deps.Now()))
	if err != nil {
		return presence{}, err
	}
	requirements, err := psuRequirementsOf(ctx, deps, catalogue, sessions)
	if err != nil {
		return presence{}, err
	}
	return presence{psu: psu, requirements: requirements}, nil
}

// RequestSync asks for a sync of the caller's own bank connections: all of them, or the one named
// by args.BankSessionID. It needs a read_write credential and fails with the not-granted error
// otherwise.
//
// Inside one retried transaction it decides admission (decideSyncAdmission) and refuses with one
// of refuseNoCredentials, refuseNoActiveSession, refuseSyncCooldown or refuseDailyLimit. A single-
// bank request joins an all-banks run that is already queued. Otherwise it enqueues a deduplicated
// sync job and creates the queued SyncRun row for it, or returns the existing run of that job.
// When the caller's headers are captured they are stored on the queued run so the fetch is
// attended. It returns the run; the sync itself happens later in RunSync.
func RequestSync(ctx context.Context, caller *Caller[Principal], args RequestSyncArgs) (golem.Row[SyncRun], error) {
	if err := requireWritable(ctx, "requestSync"); err != nil {
		return golem.Row[SyncRun]{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.Row[SyncRun]{}, err
	}
	present, err := callerPresence(ctx, deps)
	if err != nil {
		return golem.Row[SyncRun]{}, err
	}
	actor := golem.ActorFrom[Actor](ctx)
	scope := syncScopeOf(args.BankSessionID)
	var run golem.Row[SyncRun]
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		admission, err := decideSyncAdmission(ctx, tx, deps, present, scope)
		if err != nil {
			return err
		}
		if err := admission.refusal(ctx); err != nil {
			return err
		}
		var enqueued error
		run, enqueued = joinOrEnqueueSyncRun(ctx, tx, deps, actor.UserID, scope, admission.psu)
		if enqueued != nil {
			return enqueued
		}
		return joinQueuedRunAsPresent(ctx, SystemEscape(tx), run, admission.psu)
	}, golem.RetryConflicts(syncConflictRetries))
	return run, err
}

// joinOrEnqueueSyncRun returns the caller's queued all-banks run when a single-bank request can
// ride on it, and otherwise enqueues a new manual run for scope. It queues a job and writes a run
// row in that case.
func joinOrEnqueueSyncRun(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, userID golem.UUID, scope syncScope, psu enablebanking.PSUHeaders) (golem.Row[SyncRun], error) {
	if scope.oneBank {
		queued, found, err := queuedFullSync(ctx, tx.SyncRuns, deps)
		if err != nil || found {
			return queued, err
		}
	}
	return enqueueSyncRun(ctx, tx, tx.SyncRuns, deps, userID, TriggerManual, scope, psu)
}

// SyncAvailability reports, without changing anything, whether the caller could start a sync now:
// the admission state (available, read-only, no credentials, no active session, cooldown, daily
// limit reached), when it next becomes available, and when balances of the scope were last
// fetched. args.BankSessionID narrows it to one bank connection. A read-only credential gets the
// read-only state rather than an error.
func SyncAvailability(ctx context.Context, caller *Caller[Principal], args SyncAvailabilityArgs) (SyncAvailabilityResult, error) {
	deps, err := installed()
	if err != nil {
		return SyncAvailabilityResult{}, err
	}
	present, err := callerPresence(ctx, deps)
	if err != nil {
		return SyncAvailabilityResult{}, err
	}
	scope := syncScopeOf(args.BankSessionID)
	var admission syncAdmission
	var lastSynced *time.Time
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		var decided error
		if admission, decided = decideSyncAdmission(ctx, tx, deps, present, scope); decided != nil {
			return decided
		}
		lastSynced, decided = scope.lastSynced(ctx, tx)
		return decided
	})
	return SyncAvailabilityResult{State: admission.state, AvailableAt: admission.availableAt, LastSyncedAt: lastSynced}, err
}

// decideSyncAdmission decides whether the caller may sync scope, checking in order: a writable
// credential (SyncReadOnly), shared banking credentials (SyncNoCredentials), at least one usable
// session in scope (SyncNoActiveSession), the manual cooldown (cooldownAdmission) and the daily
// limit (dailyLimitAdmission). The first check that fails gives the state; otherwise the result is
// SyncAvailable.
func decideSyncAdmission(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, present presence, scope syncScope) (syncAdmission, error) {
	if !writable(golem.ActorFrom[Actor](ctx)) {
		return syncAdmission{state: SyncReadOnly}, nil
	}
	credentials, err := SystemEscape(tx).BankingCredentials.Count(ctx, BankingCredentials.Where(BankingCredentials.ID.Eq(bankingCredentialID)))
	if err != nil {
		return syncAdmission{}, err
	}
	if credentials == 0 {
		return syncAdmission{state: SyncNoCredentials}, nil
	}
	now := deps.Now()
	userID := golem.ActorFrom[Actor](ctx).UserID
	sessions, err := tx.BankSessions.Count(ctx, BankSessions.Where(scope.sessions(userID, now)))
	if err != nil {
		return syncAdmission{}, err
	}
	if sessions == 0 {
		return syncAdmission{state: SyncNoActiveSession}, nil
	}
	admission, err := cooldownAdmission(ctx, tx, deps, now)
	if err != nil || admission.state != SyncAvailable {
		return admission, err
	}
	return dailyLimitAdmission(ctx, tx, deps, present, now, scope)
}

// cooldownAdmission applies the manual cooldown: it looks at the caller's most recently finished
// sync run and returns the cooldown state with the time it ends, or available when no run has
// finished or the cooldown has passed.
func cooldownAdmission(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, now time.Time) (syncAdmission, error) {
	last, found, err := tx.SyncRuns.FindFirst(ctx,
		SyncRuns.Where(SyncRuns.FinishedAt.IsNotNull()),
		SyncRuns.OrderBy(SyncRuns.FinishedAt.Desc()),
		SyncRuns.Select(SyncRuns.FinishedAt),
	)
	if err != nil {
		return syncAdmission{}, err
	}
	if !found {
		return syncAdmission{state: SyncAvailable}, nil
	}
	finishedAt, ok := golem.Value(last, SyncRuns.FinishedAt).Get()
	if !ok {
		return syncAdmission{}, errIncompleteRow
	}
	return cooledDownAfter(finishedAt, deps, now), nil
}

// cooledDownAfter returns the cooldown state until last plus Policy.ManualCooldown, and available
// after that.
func cooledDownAfter(last time.Time, deps Dependencies, now time.Time) syncAdmission {
	availableAt := last.Add(deps.Policy.ManualCooldown)
	if now.Before(availableAt) {
		return syncAdmission{state: SyncAvailabilityCooldown, availableAt: &availableAt}
	}
	return syncAdmission{state: SyncAvailable}
}

// dailyLimitAdmission checks that a fetch is possible today. It is available with the caller's
// headers when those headers are accepted by at least one usable session in scope, because such a
// fetch is attended. Otherwise it needs a session in scope that still has unattended budget today
// (Policy.UnattendedPerDay). With none it returns SyncDailyLimitReached, available again at the
// next application midnight.
func dailyLimitAdmission(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, present presence, now time.Time, scope syncScope) (syncAdmission, error) {
	userID := golem.ActorFrom[Actor](ctx).UserID
	presentForSome, err := presenceUsedBySomeSession(ctx, tx, present, scope.sessions(userID, now))
	if err != nil {
		return syncAdmission{}, err
	}
	if presentForSome {
		return syncAdmission{state: SyncAvailable, psu: present.psu}, nil
	}
	today, err := deps.ApplicationDayOf(now)
	if err != nil {
		return syncAdmission{}, err
	}
	withBudget, err := SystemEscape(tx).BankSessions.Count(ctx, BankSessions.Where(
		scope.sessions(userID, now).And(unattendedBudgetLeft(today, deps.Policy.UnattendedPerDay)),
	))
	if err != nil {
		return syncAdmission{}, err
	}
	if withBudget > 0 {
		return syncAdmission{state: SyncAvailable}, nil
	}
	availableAt := deps.ApplicationMidnightAfter(today)
	return syncAdmission{state: SyncDailyLimitReached, availableAt: &availableAt}, nil
}

// presenceUsedBySomeSession reports whether the caller's headers make a fetch attended for at
// least one usable session matching scoped, meaning that session's bank accepts those headers.
func presenceUsedBySomeSession(ctx context.Context, tx *CallerTx[Principal], present presence, scoped golem.Predicate[BankSession]) (bool, error) {
	if !present.psu.Captured() {
		return false, nil
	}
	sessions, err := usableSessionsOf(ctx, SystemEscape(tx).BankSessions, scoped)
	if err != nil {
		return false, err
	}
	for _, session := range sessions {
		if !sessionCharged(present.psu, present.requirements[session.bank]) {
			return true, nil
		}
	}
	return false, nil
}

// unattendedBudgetLeft selects sessions whose unattended-access counter does not yet reach perDay
// on today; a counter of another day counts as unused.
func unattendedBudgetLeft(today golem.Date, perDay int) golem.Predicate[BankSession] {
	return BankSessions.UnattendedAccessDay.IsNull().
		Or(BankSessions.UnattendedAccessDay.Ne(today)).
		Or(BankSessions.UnattendedAccessCount.LT(int32(perDay)))
}

// refusal returns the refusal error matching a state that denies a sync request, and nil for an
// available state.
func (admission syncAdmission) refusal(ctx context.Context) error {
	switch admission.state {
	case SyncNoCredentials:
		return refuseNoCredentials(nil)
	case SyncNoActiveSession:
		return refuseNoActiveSession(nil)
	case SyncAvailabilityCooldown:
		return refuseSyncCooldown(nil)
	case SyncDailyLimitReached:
		return refuseDailyLimit(nil)
	case SyncReadOnly:
		return requireWritable(ctx, "requestSync")
	default:
		return nil
	}
}

// enqueueSyncRun queues a sync job for userID covering scope, deduplicated per user (and per bank
// for a single-bank scope), and returns the SyncRun row of that job, creating it as queued with
// the trigger, the request time and any captured headers when it does not exist. It writes a job
// and possibly a run row through tx and runs. It fails with the store or queue error.
func enqueueSyncRun(ctx context.Context, tx jobEnqueuer, runs syncRunStore, deps Dependencies, userID golem.UUID, trigger SyncTrigger, scope syncScope, psu enablebanking.PSUHeaders) (golem.Row[SyncRun], error) {
	pending, err := scope.job(deps).New(scope.payload(userID, trigger), queue.Dedupe(scope.dedupeKey(userID)))
	if err != nil {
		return golem.Row[SyncRun]{}, err
	}
	jobID, err := tx.Enqueue(ctx, pending)
	if err != nil {
		return golem.Row[SyncRun]{}, err
	}
	existing, found, err := runs.FindFirst(ctx, SyncRuns.Where(runOfJob(jobID)), syncRunReturned())
	if err != nil || found {
		return existing, err
	}
	psuColumn, err := psuHeadersColumn(psu)
	if err != nil {
		return golem.Row[SyncRun]{}, err
	}
	return runs.Create(ctx, SyncRuns.Create(
		SyncRuns.UserID.Create(userID),
		SyncRuns.JobID.Create(string(jobID)),
		SyncRuns.Trigger.Create(trigger),
		SyncRuns.Status.Create(SyncQueued),
		SyncRuns.RequestedAt.Create(deps.Now()),
		psuColumn,
	), syncRunReturned())
}

// psuHeadersColumn returns the create value for a run's stored headers: the encoded headers, or
// null when none were captured.
func psuHeadersColumn(psu enablebanking.PSUHeaders) (golem.CreateValue[SyncRun], error) {
	if !psu.Captured() {
		return SyncRuns.PSUHeaders.CreateNull(), nil
	}
	encoded, err := encodePSUHeaders(psu)
	if err != nil {
		return nil, err
	}
	return SyncRuns.PSUHeaders.Create(encoded), nil
}

// encodePSUHeaders serialises captured headers for storage on a sync run.
func encodePSUHeaders(psu enablebanking.PSUHeaders) (string, error) {
	encoded, err := json.Marshal(psu)
	if err != nil {
		return "", fmt.Errorf("encode PSU headers: %w", err)
	}
	return string(encoded), nil
}

// joinQueuedRunAsPresent stores the caller's captured headers on run when it is still queued and
// has none, so a run that was already queued becomes attended. It does nothing without captured
// headers.
func joinQueuedRunAsPresent(ctx context.Context, tx *SystemTx[Principal], run golem.Row[SyncRun], psu enablebanking.PSUHeaders) error {
	if !psu.Captured() {
		return nil
	}
	id, ok := golem.Value(run, SyncRuns.ID).Get()
	if !ok {
		return errIncompleteRow
	}
	encoded, err := encodePSUHeaders(psu)
	if err != nil {
		return err
	}
	_, err = tx.SyncRuns.UpdateMany(ctx,
		SyncRuns.ID.Eq(id).And(SyncRuns.Status.Eq(SyncQueued)).And(SyncRuns.PSUHeaders.IsNull()),
		SyncRuns.UpdateMany(SyncRuns.PSUHeaders.Set(encoded)),
	)
	return err
}

// psuHeadersOf decodes the headers stored on a sync run row, returning nil when none are stored.
func psuHeadersOf(row golem.Row[SyncRun]) (enablebanking.PSUHeaders, error) {
	encoded, present := golem.Value(row, SyncRuns.PSUHeaders).Get()
	if !present {
		return nil, nil
	}
	var psu enablebanking.PSUHeaders
	if err := json.Unmarshal([]byte(encoded), &psu); err != nil {
		return nil, fmt.Errorf("decode PSU headers: %w", err)
	}
	return psu, nil
}

// runOfJob selects the sync run created for a queue job.
func runOfJob(jobID queue.JobID) golem.Predicate[SyncRun] {
	return SyncRuns.JobID.Compare(golem.DefaultComparison()).Eq(string(jobID))
}

// runIsRunning selects the run with the given id while it is still in the running state. Every
// update by a handler is conditioned on it, so a run finished elsewhere is never overwritten.
func runIsRunning(id golem.UUID) golem.Predicate[SyncRun] {
	return SyncRuns.ID.Eq(id).And(SyncRuns.Status.Eq(SyncRunning))
}

// EnqueueDueSyncs is called by the system on a schedule. For every user that has a usable bank
// session it enqueues a scheduled all-banks sync when none was requested within Policy.Interval
// (or none ever). Each user is handled in its own transaction; failures are joined and do not stop
// the other users.
func EnqueueDueSyncs(ctx context.Context, system System[Principal], deps Dependencies) error {
	users, err := usersWithUsableSessions(ctx, system, deps.Now())
	if err != nil {
		return err
	}
	var failures []error
	for _, userID := range users {
		if err := enqueueSyncIfDue(ctx, system, deps, userID); err != nil {
			failures = append(failures, fmt.Errorf("schedule sync for user %s: %w", userID, err))
		}
	}
	return errors.Join(failures...)
}

// usersWithUsableSessions returns each user who has at least one usable (active, unexpired) bank
// session, once.
func usersWithUsableSessions(ctx context.Context, system System[Principal], now time.Time) ([]golem.UUID, error) {
	sessions, err := readAllPages(
		syncPageSize,
		func(after []golem.ReadOption[BankSession]) ([]golem.Row[BankSession], error) {
			return system.BankSessions.FindMany(ctx, append([]golem.ReadOption[BankSession]{
				BankSessions.Where(usableSession(now)),
				BankSessions.OrderBy(BankSessions.ID.Asc()),
				BankSessions.Take(syncPageSize),
				BankSessions.Select(BankSessions.ID, BankSessions.UserID),
			}, after...)...)
		},
		func(session golem.Row[BankSession]) (golem.UUID, error) {
			id, ok := golem.Value(session, BankSessions.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		BankSessions.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	var users []golem.UUID
	seen := make(map[golem.UUID]struct{})
	for _, session := range sessions {
		userID, ok := golem.Value(session, BankSessions.UserID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		if _, duplicate := seen[userID]; !duplicate {
			seen[userID] = struct{}{}
			users = append(users, userID)
		}
	}
	return users, nil
}

// enqueueSyncIfDue enqueues a scheduled all-banks sync run for userID when syncIsDue says so, in
// one retried transaction.
func enqueueSyncIfDue(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		due, err := syncIsDue(ctx, tx, deps, userID)
		if err != nil || !due {
			return err
		}
		_, err = enqueueSyncRun(ctx, tx, tx.SyncRuns, deps, userID, TriggerScheduled, allBanks, nil)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
}

// syncIsDue reports whether userID has no sync run yet, or the latest one was requested at least
// Policy.Interval ago.
func syncIsDue(ctx context.Context, tx *SystemTx[Principal], deps Dependencies, userID golem.UUID) (bool, error) {
	latest, found, err := tx.SyncRuns.FindFirst(ctx,
		SyncRuns.Where(SyncRuns.UserID.Eq(userID)),
		SyncRuns.OrderBy(SyncRuns.RequestedAt.Desc()),
		SyncRuns.Select(SyncRuns.RequestedAt),
	)
	if err != nil || !found {
		return !found, err
	}
	requestedAt, ok := golem.Value(latest, SyncRuns.RequestedAt).Get()
	if !ok {
		return false, errIncompleteRow
	}
	return !deps.Now().Before(requestedAt.Add(deps.Policy.Interval)), nil
}

// syncRun is the handler's working view of the sync run being executed: its id and owner, what
// triggered it, the headers of an attended run, when it started, the number of entries already
// skipped before this attempt, and whether this attempt resumes a run that was already running
// (headers are then dropped).
type syncRun struct {
	id            golem.UUID
	userID        golem.UUID
	trigger       SyncTrigger
	psu           enablebanking.PSUHeaders
	startedAt     golem.Null[time.Time]
	skippedBefore int32
	resuming      bool
}

// RunSync is the queue handler of a sync job, called by the system. It syncs the user's usable
// bank sessions and records the outcome on the job's SyncRun.
//
// Stages: beginSyncRun moves the run from queued to running (or resumes a running one); the shared
// banking clients are built, and missing or invalid credentials end the run as failed with
// codeCredentialsInvalid; the scope and its usable sessions are read, with none ending the run as
// failed with codeNoActiveSession; syncAndConclude then syncs each session and concludes the run.
// Any outcome the queue will retry is recorded on the run (recordRetry), including the last
// attempt; the unattended-access allowance taken without any bank call is refunded only when
// another attempt follows.
//
// It returns nil for a succeeded run. A partial or failed run completes the job with an error code
// (queue.CompletedWith) and is not retried. Transient bank failures, rate limits and a bank's
// daily limit return retry errors, and store errors are returned as they are. A job with no run
// row, or an invalid bank session id in its payload, is terminal.
func RunSync(ctx context.Context, system System[Principal], deps Dependencies, job queue.Job[SyncPayload]) error {
	run, proceed, err := beginSyncRun(ctx, system, deps, job.ID)
	if err != nil || !proceed {
		return err
	}
	clients, err := sharedBankClients(ctx, system, deps)
	if errors.Is(err, errNoBankCredentials) || errors.Is(err, errCredentialsInvalid) {
		return concludeWithoutBank(ctx, system, deps, run, codeCredentialsInvalid, err)
	}
	if err != nil {
		return err
	}
	scope, err := syncScopeOfPayload(job.Payload)
	if err != nil {
		return queue.Terminal(err)
	}
	sessions, err := usableSessionsOf(ctx, system.BankSessions, scope.sessions(run.userID, deps.Now()))
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		return concludeWithoutBank(ctx, system, deps, run, codeNoActiveSession, errors.New("no usable bank session"))
	}
	tally := syncTally{skipped: run.skippedBefore}
	outcome := syncAndConclude(ctx, system, deps, clients, run, sessions, &tally)
	if attemptWillRepeat(job, outcome) {
		refundUnattendedAccess(ctx, system, deps, run, tally.chargesWithoutBankCalls())
	}
	if queue.Classify(outcome).Resolution == queue.ResolutionRetry {
		recordRetry(ctx, system, deps, run, outcome)
	}
	return outcome
}

// recordRetry notes a retry-classified outcome on the running run, including on the last attempt:
// it clears the headers and the previous error code, setting codeBankDailyLimit when the bank's
// daily limit caused it. MarkSyncFailed later keeps the code recorded here. It is
// best effort and only logs when the update fails.
func recordRetry(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, outcome error) {
	cause := SyncRuns.ErrorCode.Null()
	if errors.Is(outcome, errBankDailyLimit) {
		cause = SyncRuns.ErrorCode.Set(codeBankDailyLimit)
	}
	update := SyncRuns.UpdateMany(cause, SyncRuns.PSUHeaders.Null())
	if _, err := system.SyncRuns.UpdateMany(context.WithoutCancel(ctx), runIsRunning(run.id), update); err != nil {
		deps.Log.WarnContext(ctx, "sync could not record its retry", "run_id", run.id.String(), "error", err.Error())
	}
}

// syncAndConclude syncs each session in order, stopping at the first error, which it returns, and
// otherwise concludes the run from the accumulated tally.
func syncAndConclude(ctx context.Context, system System[Principal], deps Dependencies, clients bankClients, run syncRun, sessions []syncSessionRef, tally *syncTally) error {
	for _, session := range sessions {
		if err := syncSession(ctx, system, deps, clients, run, session, tally); err != nil {
			return err
		}
	}
	return concludeSync(ctx, system, deps, run, *tally)
}

// attemptWillRepeat reports whether outcome makes the queue run the job again: it is a retry error
// and either does not count against the attempts or leaves attempts to spare.
func attemptWillRepeat(job queue.Job[SyncPayload], outcome error) bool {
	classified := queue.Classify(outcome)
	return classified.Resolution == queue.ResolutionRetry && (classified.Uncounted || job.Attempt < job.MaxAttempts)
}

// beginSyncRun finds the run of a job and claims it for this handler. A queued run is switched to
// running with its start time, only if it is still queued; losing that race returns no run to
// process. A running run (a retry or a restarted handler) is loaded as resumed. A run in any other
// state means there is nothing to do. It returns the run and whether to proceed; a missing run is
// terminal with errSyncRunMissing.
func beginSyncRun(ctx context.Context, system System[Principal], deps Dependencies, jobID queue.JobID) (syncRun, bool, error) {
	row, found, err := system.SyncRuns.FindFirst(ctx,
		SyncRuns.Where(runOfJob(jobID)),
		SyncRuns.Select(SyncRuns.ID, SyncRuns.Status),
	)
	if err != nil {
		return syncRun{}, false, err
	}
	if !found {
		return syncRun{}, false, queue.Terminal(errSyncRunMissing)
	}
	id, idOK := golem.Value(row, SyncRuns.ID).Get()
	status, statusOK := golem.Value(row, SyncRuns.Status).Get()
	if !idOK || !statusOK {
		return syncRun{}, false, errIncompleteRow
	}
	switch status {
	case SyncRunning:
		run, err := loadSyncRun(ctx, system, id)
		return run.resumed(), err == nil, err
	case SyncQueued:
		started, err := system.SyncRuns.UpdateMany(ctx,
			SyncRuns.ID.Eq(id).And(SyncRuns.Status.Eq(SyncQueued)),
			SyncRuns.UpdateMany(SyncRuns.Status.Set(SyncRunning), SyncRuns.StartedAt.Set(deps.Now())),
		)
		if err != nil || started == 0 {
			return syncRun{}, false, err
		}
		run, err := loadSyncRun(ctx, system, id)
		return run, err == nil, err
	default:
		return syncRun{}, false, nil
	}
}

// loadSyncRun reads the fields of the run row that the handler needs. It fails with
// errIncompleteRow when a required column is missing.
func loadSyncRun(ctx context.Context, system System[Principal], id golem.UUID) (syncRun, error) {
	row, err := system.SyncRuns.FindUnique(ctx, SyncRuns.ByID.Value(id),
		SyncRuns.Select(SyncRuns.UserID, SyncRuns.Trigger, SyncRuns.PSUHeaders, SyncRuns.StartedAt, SyncRuns.EntriesSkipped))
	if err != nil {
		return syncRun{}, err
	}
	userID, userOK := golem.Value(row, SyncRuns.UserID).Get()
	trigger, triggerOK := golem.Value(row, SyncRuns.Trigger).Get()
	skipped, skippedOK := golem.Value(row, SyncRuns.EntriesSkipped).Get()
	if !userOK || !triggerOK || !skippedOK {
		return syncRun{}, errIncompleteRow
	}
	var startedAt golem.Null[time.Time]
	if at, present := golem.Value(row, SyncRuns.StartedAt).Get(); present {
		startedAt = golem.Null[time.Time]{Value: at, Valid: true}
	}
	psu, err := psuHeadersOf(row)
	if err != nil {
		return syncRun{}, err
	}
	return syncRun{id: id, userID: userID, trigger: trigger, psu: psu, startedAt: startedAt, skippedBefore: skipped}, nil
}

// resumed returns the run marked as resumed, with its headers dropped because a resumed fetch is
// never attended.
func (r syncRun) resumed() syncRun {
	r.psu = nil
	r.resuming = true
	return r
}

// isSealingFailure reports whether err means a stored secret could not be opened, either because
// it is corrupt or its encryption version is unsupported.
func isSealingFailure(err error) bool {
	return errors.Is(err, secrets.ErrOpenFailed) || errors.Is(err, secrets.ErrUnsupportedVersion)
}

// syncSessionRef identifies a bank session to sync and the bank it belongs to.
type syncSessionRef struct {
	id   golem.UUID
	bank enablebanking.ASPSP
}

// usableSessionsOf returns the sessions matching scoped, oldest first, up to one page. The
// predicate is expected to select usable sessions; it fails with errIncompleteRow when a column is
// missing.
func usableSessionsOf(ctx context.Context, sessionsStore bankSessionReader, scoped golem.Predicate[BankSession]) ([]syncSessionRef, error) {
	rows, err := sessionsStore.FindMany(ctx,
		BankSessions.Where(scoped),
		BankSessions.OrderBy(BankSessions.CreatedAt.Asc(), BankSessions.ID.Asc()),
		BankSessions.Take(syncPageSize),
		BankSessions.Select(BankSessions.ID, BankSessions.AspspName, BankSessions.AspspCountry),
	)
	if err != nil {
		return nil, err
	}
	sessions := make([]syncSessionRef, 0, len(rows))
	for _, row := range rows {
		id, hasID := golem.Value(row, BankSessions.ID).Get()
		bankName, hasBankName := golem.Value(row, BankSessions.AspspName).Get()
		country, hasCountry := golem.Value(row, BankSessions.AspspCountry).Get()
		if !hasID || !hasBankName || !hasCountry {
			return nil, errIncompleteRow
		}
		sessions = append(sessions, syncSessionRef{id: id, bank: enablebanking.ASPSP{Name: bankName, Country: country}})
	}
	return sessions, nil
}

// syncSession syncs the accounts of one bank session into the store and records each account's
// result on tally.
//
// Accounts the resumed run already fetched (a balance stored since the run began) count as synced
// and are skipped. For the rest, sessionAccessOf decides whether the fetch is attended; an
// unattended one reserves a unit of the session's daily budget first, and when none is left the
// session is skipped and counted as budget-skipped. Accounts are then fetched and mapped
// (prepareSessionAccounts) and saved one by one (persistPreparedAccount). A session whose bank
// reported it ended is revoked afterwards.
//
// It returns an error from the store or context, or the retry error of a rate limit; per-account
// bank failures are recorded on tally instead.
func syncSession(ctx context.Context, system System[Principal], deps Dependencies, clients bankClients, run syncRun, session syncSessionRef, tally *syncTally) error {
	accounts, err := listSessionAccounts(ctx, system, session.id, deps.Now())
	if err != nil {
		return err
	}
	fetched, remaining, err := splitByRunProgress(ctx, system, run, accounts)
	if err != nil {
		return err
	}
	for _, account := range fetched {
		tally.record(session, account, accountResult{})
	}
	if len(fetched) > 0 && len(remaining) == 0 {
		return nil
	}
	access, err := sessionAccessOf(ctx, deps, clients.catalogue, run, session)
	if err != nil {
		return err
	}
	if access.charged {
		charge, allowed, err := chargeUnattendedAccess(ctx, system, deps, session.id)
		if err != nil {
			return err
		}
		if !allowed {
			tally.budgetSkipped++
			return nil
		}
		tally.charges = append(tally.charges, charge)
	}
	client := clients.data.WithPSUHeaders(access.psuHeaders)
	prepared, deferred := prepareSessionAccounts(ctx, deps, client, session, remaining, tally)
	for _, accountData := range prepared {
		result, err := persistPreparedAccount(ctx, system, run, accountData)
		if err != nil {
			return err
		}
		deps.Log.InfoContext(ctx, "sync account window",
			"run_id", run.id.String(), "account_id", accountData.account.id.String(), "bank", session.bank.Name, "days", accountData.windowDays)
		tally.record(session, accountData.account, result)
	}
	if tally.sessionEnded(session.id) {
		if err := revokeSession(ctx, system, deps, session.id); err != nil {
			return err
		}
	}
	return deferred
}

// prepareSessionAccounts fetches and maps each account in turn with the bank client and returns
// those ready to save. An account that failed is recorded on tally. A rate limit stops the loop
// and returns the accounts prepared so far together with a retry error that waits for the bank's
// delay. A failure that ends fetching for the session (the session ended or the bank's daily
// limit) records the same result for all remaining accounts and stops without an error. It fails
// only when the context ends or the fetch date cannot be derived.
func prepareSessionAccounts(ctx context.Context, deps Dependencies, client *enablebanking.Client, session syncSessionRef, accounts []syncAccountRef, tally *syncTally) ([]preparedAccount, error) {
	prepared := make([]preparedAccount, 0, len(accounts))
	for i, account := range accounts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tally.bankCalled(session.id)
		accountData, result, ready, err := prepareAccount(ctx, deps, client, account)
		if err != nil {
			return nil, err
		}
		if ready {
			prepared = append(prepared, accountData)
			continue
		}
		tally.record(session, account, result)
		if result.failure.kind == failureRateLimited {
			return prepared, queue.RetryIn(rateLimitDelay(result.failure), result.failure.err)
		}
		if result.failure.endsSessionFetching() {
			for _, unfetched := range accounts[i+1:] {
				tally.record(session, unfetched, result)
			}
			return prepared, nil
		}
	}
	return prepared, nil
}

// sessionAccess says how a session is fetched: with which user headers, and whether the fetch uses
// up the session's unattended budget.
type sessionAccess struct {
	psuHeaders enablebanking.PSUHeaders
	charged    bool
}

// sessionAccessOf decides how the run fetches a session. An attended run whose headers cover the
// bank's requirement fetches with those headers and costs nothing. Any other fetch is unattended
// and charged, except for a run triggered by a new connection, which is free. It queries the
// bank's requirement only for attended runs.
func sessionAccessOf(ctx context.Context, deps Dependencies, catalogue *enablebanking.Client, run syncRun, session syncSessionRef) (sessionAccess, error) {
	var requirement bankPSURequirement
	if run.psu.Captured() {
		learned, err := psuRequirementOf(ctx, deps, catalogue, session.bank)
		if err != nil {
			return sessionAccess{}, err
		}
		requirement = learned
	}
	if !sessionCharged(run.psu, requirement) {
		return sessionAccess{psuHeaders: run.psu}, nil
	}
	return sessionAccess{charged: run.trigger != TriggerConnection}, nil
}

// bankPSURequirement is which user headers a bank requires and whether that is known.
type bankPSURequirement struct {
	headers []string
	known   bool
}

// psuRequirementsOf learns the header requirement of each distinct bank in sessions. It fails when
// the context ends.
func psuRequirementsOf(ctx context.Context, deps Dependencies, catalogue *enablebanking.Client, sessions []syncSessionRef) (map[enablebanking.ASPSP]bankPSURequirement, error) {
	requirements := make(map[enablebanking.ASPSP]bankPSURequirement, len(sessions))
	for _, session := range sessions {
		if _, learned := requirements[session.bank]; learned {
			continue
		}
		requirement, err := psuRequirementOf(ctx, deps, catalogue, session.bank)
		if err != nil {
			return nil, err
		}
		requirements[session.bank] = requirement
	}
	return requirements, nil
}

// psuRequirementOf learns which headers a bank requires through the shared requirement cache. When
// it cannot be learned it logs a warning and returns an unknown requirement, so the fetch is
// treated as unattended. It fails only when the context ends.
func psuRequirementOf(ctx context.Context, deps Dependencies, catalogue *enablebanking.Client, bank enablebanking.ASPSP) (bankPSURequirement, error) {
	required, known, err := deps.PSURequirements.Of(ctx, catalogue, bank, deps.Now())
	if ctxErr := ctx.Err(); ctxErr != nil {
		return bankPSURequirement{}, ctxErr
	}
	if err != nil {
		deps.Log.WarnContext(ctx, "could not learn which user headers the bank requires, so its fetch counts as background",
			"bank", bank.Name, "error", err.Error())
		return bankPSURequirement{}, nil
	}
	return bankPSURequirement{headers: required, known: known}, nil
}

// sessionCharged reports whether a fetch uses up unattended budget: always without captured
// headers, and with them whenever the bank's requirement is unknown or the headers do not cover
// it.
func sessionCharged(psu enablebanking.PSUHeaders, requirement bankPSURequirement) bool {
	return !psu.Captured() || !requirement.known || !psu.Covers(requirement.headers)
}

// rateLimitDelay returns the wait the bank asked for, or defaultRateLimitDelay when it named none.
func rateLimitDelay(failure *bankFailure) time.Duration {
	if failure.retryAfter > 0 {
		return failure.retryAfter
	}
	return defaultRateLimitDelay
}

// unattendedCharge records that one unit of a session's unattended budget was taken on a given
// application day, so it can be refunded.
type unattendedCharge struct {
	sessionID golem.UUID
	day       golem.Date
}

// chargeUnattendedAccess takes one unit of the session's unattended-access budget for today
// (Policy.UnattendedPerDay per session per application day) in a retried transaction. It returns
// the charge and whether it was allowed; an exhausted budget is allowed=false, not an error. It
// writes the session's counter.
func chargeUnattendedAccess(ctx context.Context, system System[Principal], deps Dependencies, sessionID golem.UUID) (unattendedCharge, bool, error) {
	today, err := deps.ApplicationToday()
	if err != nil {
		return unattendedCharge{}, false, err
	}
	allowed := false
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		used, err := unattendedAccessUsed(ctx, tx, sessionID, today)
		if err != nil || int(used) >= deps.Policy.UnattendedPerDay {
			return err
		}
		allowed = true
		return setUnattendedAccessUsed(ctx, tx, sessionID, today, used+1)
	}, golem.RetryConflicts(syncConflictRetries))
	return unattendedCharge{sessionID: sessionID, day: today}, allowed, err
}

// refundUnattendedAccess gives back each charge, never below zero, on a context detached from
// cancellation. It is best effort: a failure is logged and the remaining charges are still
// refunded.
func refundUnattendedAccess(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, charges []unattendedCharge) {
	detached := context.WithoutCancel(ctx)
	for _, charge := range charges {
		err := system.Transaction(detached, func(tx *SystemTx[Principal]) error {
			used, err := unattendedAccessUsed(detached, tx, charge.sessionID, charge.day)
			if err != nil || used == 0 {
				return err
			}
			return setUnattendedAccessUsed(detached, tx, charge.sessionID, charge.day, used-1)
		}, golem.RetryConflicts(syncConflictRetries))
		if err != nil {
			deps.Log.WarnContext(ctx, "sync could not refund an unattended access of a retried attempt",
				"run_id", run.id.String(), "session_id", charge.sessionID.String(), "error", err.Error())
		}
	}
}

// unattendedAccessUsed returns how many unattended fetches the session has used on day, zero when
// its counter belongs to another day.
func unattendedAccessUsed(ctx context.Context, tx *SystemTx[Principal], sessionID golem.UUID, day golem.Date) (int32, error) {
	row, err := tx.BankSessions.FindUnique(ctx, BankSessions.ByID.Value(sessionID),
		BankSessions.Select(BankSessions.UnattendedAccessDay, BankSessions.UnattendedAccessCount))
	if err != nil {
		return 0, err
	}
	if accessDay, present := golem.Value(row, BankSessions.UnattendedAccessDay).Get(); !present || accessDay != day {
		return 0, nil
	}
	used, ok := golem.Value(row, BankSessions.UnattendedAccessCount).Get()
	if !ok {
		return 0, errIncompleteRow
	}
	return used, nil
}

// setUnattendedAccessUsed stores the session's unattended-access counter as used for day.
func setUnattendedAccessUsed(ctx context.Context, tx *SystemTx[Principal], sessionID golem.UUID, day golem.Date, used int32) error {
	_, err := tx.BankSessions.Update(ctx, BankSessions.ByID.Value(sessionID), BankSessions.Update(
		BankSessions.UnattendedAccessDay.Set(day),
		BankSessions.UnattendedAccessCount.Set(used),
	))
	return err
}

// transactionWindowDays are the history windows, in days, tried for an account that has never been
// fetched under its session, longest first.
var transactionWindowDays = []int{730, 180, 90}

// resumeMaxDays caps how far back a later fetch reaches, and resumeOverlapDays is the minimum
// overlap so lines that change after booking are fetched again.
const (
	resumeMaxDays     = 180
	resumeOverlapDays = 30
)

// syncAccountRef is the account data a sync needs: its ids, the bank's id for it, its currency and
// type, whether it is being fetched for the first time under this session (firstFetch), and the
// history windows to try.
type syncAccountRef struct {
	id          golem.UUID
	sessionID   golem.UUID
	externalID  string
	currency    string
	accountType string
	firstFetch  bool
	windowDays  []int
}

// listSessionAccounts returns the accounts of a session with the history windows each one should
// be fetched with. An account first fetched under another session, or never fetched, is a first
// fetch. It fails with errIncompleteRow when a column is missing.
func listSessionAccounts(ctx context.Context, system System[Principal], sessionID golem.UUID, now time.Time) ([]syncAccountRef, error) {
	rows, err := system.Accounts.FindMany(ctx,
		Accounts.Where(Accounts.BankSessionID.Eq(sessionID)),
		Accounts.OrderBy(Accounts.ID.Asc()),
		Accounts.Take(syncPageSize),
		Accounts.Select(Accounts.ID, Accounts.ExternalID, Accounts.Currency, Accounts.AccountType, Accounts.FetchedSessionID),
	)
	if err != nil {
		return nil, err
	}
	accounts := make([]syncAccountRef, 0, len(rows))
	for _, row := range rows {
		id, idOK := golem.Value(row, Accounts.ID).Get()
		externalID, externalOK := golem.Value(row, Accounts.ExternalID).Get()
		currency, currencyOK := golem.Value(row, Accounts.Currency).Get()
		accountType, accountTypeOK := golem.Value(row, Accounts.AccountType).Get()
		if !idOK || !externalOK || !currencyOK || !accountTypeOK {
			return nil, errIncompleteRow
		}
		fetchedSession, fetchedBefore := golem.Value(row, Accounts.FetchedSessionID).Get()
		account := syncAccountRef{id: id, sessionID: sessionID, externalID: externalID, currency: currency, accountType: accountType,
			firstFetch: !fetchedBefore || fetchedSession != sessionID}
		if account.windowDays, err = transactionWindows(ctx, system, account, now); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

// splitByRunProgress separates the accounts a resumed run already fetched, those with a balance
// stored since the run started, from the ones still to do. A run that is not resuming has nothing
// fetched.
func splitByRunProgress(ctx context.Context, system System[Principal], run syncRun, accounts []syncAccountRef) (fetched, remaining []syncAccountRef, err error) {
	if !run.resuming || !run.startedAt.Valid {
		return nil, accounts, nil
	}
	for _, account := range accounts {
		balances, err := system.Balances.Count(ctx, Balances.Where(
			Balances.AccountID.Eq(account.id).And(Balances.FetchedAt.GTE(run.startedAt.Value))))
		if err != nil {
			return nil, nil, err
		}
		if balances > 0 {
			fetched = append(fetched, account)
		} else {
			remaining = append(remaining, account)
		}
	}
	return fetched, remaining, nil
}

// transactionWindows returns the windows to try for an account, in order. A first fetch uses
// transactionWindowDays. Otherwise the first window reaches back to the resume point
// (daysToResumeFrom), followed by every standard window shorter than it, to fall back on when the
// bank refuses a period.
func transactionWindows(ctx context.Context, system System[Principal], account syncAccountRef, now time.Time) ([]int, error) {
	if account.firstFetch {
		return transactionWindowDays, nil
	}
	resumeDays, err := daysToResumeFrom(ctx, system, account.id, now)
	if err != nil {
		return nil, err
	}
	windows := []int{resumeDays}
	for _, shorter := range transactionWindowDays {
		if shorter < resumeDays {
			windows = append(windows, shorter)
		}
	}
	return windows, nil
}

// daysToResumeFrom returns how many days back the next fetch of an account should start: from the
// resume date (resumeDate) to today in UTC, kept between resumeOverlapDays and resumeMaxDays, and
// resumeMaxDays when the account has nothing stored to resume from.
func daysToResumeFrom(ctx context.Context, system System[Principal], accountID golem.UUID, now time.Time) (int, error) {
	start, found, err := resumeDate(ctx, system, accountID)
	if err != nil || !found {
		return resumeMaxDays, err
	}
	utc := now.UTC()
	today := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	days := int(today.Sub(dayOf(start)).Hours() / 24)
	return min(max(days, resumeOverlapDays), resumeMaxDays), nil
}

// resumeDate returns the date a later fetch should start from, and whether there is one. It is
// resumeOverlapDays before the latest booked line, or the oldest live pending line when that is
// earlier; with no booked line it is the oldest live pending line.
func resumeDate(ctx context.Context, system System[Principal], accountID golem.UUID) (golem.Date, bool, error) {
	lastBooked, booked, err := boundaryEffectiveDate(ctx, system,
		Records.AccountID.Eq(accountID).And(Records.Status.Eq(RecordBooked)),
		Records.OrderBy(Records.EffectiveDate.Desc()))
	if err != nil {
		return golem.Date{}, false, err
	}
	oldestPending, pending, err := boundaryEffectiveDate(ctx, system,
		Records.AccountID.Eq(accountID).And(Records.Status.Eq(RecordPending)).And(Records.GoneAt.IsNull()),
		Records.OrderBy(Records.EffectiveDate.Asc()))
	if err != nil {
		return golem.Date{}, false, err
	}
	if !booked {
		return oldestPending, pending, nil
	}
	start, err := golem.DateFromTime(dayOf(lastBooked).AddDate(0, 0, -resumeOverlapDays))
	if err != nil {
		return golem.Date{}, false, err
	}
	if pending && dayOf(oldestPending).Before(dayOf(start)) {
		return oldestPending, true, nil
	}
	return start, true, nil
}

// boundaryEffectiveDate returns the effective date of the first record matching where in the given
// order, and whether one exists.
func boundaryEffectiveDate(ctx context.Context, system System[Principal], where golem.Predicate[Record], order golem.ReadOption[Record]) (golem.Date, bool, error) {
	row, found, err := system.Records.FindFirst(ctx, Records.Where(where), order, Records.Select(Records.EffectiveDate))
	if err != nil || !found {
		return golem.Date{}, false, err
	}
	date, ok := golem.Value(row, Records.EffectiveDate).Get()
	if !ok {
		return golem.Date{}, false, errIncompleteRow
	}
	return date, true, nil
}

// failureKind classifies why an account could not be fetched, which decides whether and when the
// run is retried or how it ends.
type failureKind int

const (
	failureTransient failureKind = iota
	failureRateLimited
	failureBankDailyLimit
	failureAccessDenied
	failurePSUHeadersIncomplete
	failurePermanent
)

// String returns the name of a failure kind as logged; the bank daily limit and incomplete-headers
// kinds use their error codes.
func (kind failureKind) String() string {
	switch kind {
	case failureTransient:
		return "transient"
	case failureRateLimited:
		return "rate_limited"
	case failureBankDailyLimit:
		return codeBankDailyLimit
	case failureAccessDenied:
		return "access_denied"
	case failurePSUHeadersIncomplete:
		return codePSUIncomplete
	default:
		return "permanent"
	}
}

// bankFailure is a classified bank error: its kind, the delay the bank asked for, whether the bank
// ended the session, and the underlying error.
type bankFailure struct {
	kind         failureKind
	retryAfter   time.Duration
	sessionEnded bool
	err          error
}

// endsSessionFetching reports whether the failure makes fetching the session's remaining accounts
// pointless: the session ended or the bank's daily limit was reached.
func (f *bankFailure) endsSessionFetching() bool {
	return f.sessionEnded || f.kind == failureBankDailyLimit
}

// bankResponse returns the bank's response body for a failure caused by a bank API error, with the
// headers sent redacted, or an empty string for any other error.
func (f *bankFailure) bankResponse(sent enablebanking.PSUHeaders) string {
	var apiErr *enablebanking.APIError
	if !errors.As(f.err, &apiErr) {
		return ""
	}
	return sent.Redact(apiErr.Body())
}

// classifyBankError maps an error from the bank client to a bankFailure. An ended session is
// access denied and ends the session; the bank's daily limit, a rate limit, incomplete user
// headers and access denied have their own kinds; retryable API errors and network errors are
// transient; everything else is permanent.
func classifyBankError(err error) *bankFailure {
	var apiErr *enablebanking.APIError
	var netErr net.Error
	switch {
	case errors.As(err, &apiErr) && apiErr.SessionEnded():
		return &bankFailure{kind: failureAccessDenied, sessionEnded: true, err: err}
	case errors.As(err, &apiErr) && apiErr.BankLimitReached():
		return &bankFailure{kind: failureBankDailyLimit, retryAfter: apiErr.RetryAfter, err: err}
	case errors.As(err, &apiErr) && apiErr.RateLimited():
		return &bankFailure{kind: failureRateLimited, retryAfter: apiErr.RetryAfter, err: err}
	case errors.As(err, &apiErr) && apiErr.PSUHeadersIncomplete():
		return &bankFailure{kind: failurePSUHeadersIncomplete, err: err}
	case errors.As(err, &apiErr) && apiErr.AccessDenied():
		return &bankFailure{kind: failureAccessDenied, err: err}
	case errors.As(err, &apiErr) && apiErr.Retryable():
		return &bankFailure{kind: failureTransient, err: err}
	case errors.As(err, &netErr):
		return &bankFailure{kind: failureTransient, err: err}
	default:
		return &bankFailure{kind: failurePermanent, err: err}
	}
}

// accountResult is what syncing one account produced: lines newly stored, entries skipped as
// unreadable, and the failure if it did not sync.
type accountResult struct {
	ingested int32
	skipped  int32
	failure  *bankFailure
}

// preparedAccount is an account fetched and mapped but not yet saved, with the time of the fetch
// and the window, in days, the bank actually returned.
type preparedAccount struct {
	account    syncAccountRef
	mapped     mappedAccount
	fetchedAt  time.Time
	windowDays int
}

// prepareAccount fetches an account's transactions and balances and maps them. It returns the
// prepared account and ready=true on success. A bank error becomes a failed accountResult, and an
// account whose data cannot be mapped at all fails permanently with the skipped count, in both
// cases with ready=false and no error. It returns an error only when the context ends or the fetch
// date cannot be derived. Balances are dated by the application-zone day of the fetch.
func prepareAccount(ctx context.Context, deps Dependencies, client *enablebanking.Client, account syncAccountRef) (preparedAccount, accountResult, bool, error) {
	now := deps.Now()
	fetched, err := fetchAccountData(ctx, client, account, now)
	if err != nil {
		result, failureErr := failedAccount(ctx, err)
		return preparedAccount{}, result, false, failureErr
	}
	fetchedOn, err := deps.ApplicationDayOf(now)
	if err != nil {
		return preparedAccount{}, accountResult{}, false, err
	}
	mapped, err := mapAccountData(fetched, fetchedOn)
	if err != nil {
		return preparedAccount{}, accountResult{skipped: mapped.skipped, failure: &bankFailure{kind: failurePermanent, err: err}}, false, nil
	}
	return preparedAccount{account: account, mapped: mapped, fetchedAt: now, windowDays: fetched.windowDays}, accountResult{}, true, nil
}

// persistPreparedAccount saves one prepared account in the order the data depends on: it ingests
// the lines as a fetch covering the window (IngestRecords), adds the number of lines inserted to
// the run's counter, stores the balances and backfills a missing account currency
// (recordBalances), and records the session the account was fetched under. It returns the lines
// inserted and entries skipped, or the first store error; earlier steps stay committed.
func persistPreparedAccount(ctx context.Context, system System[Principal], run syncRun, prepared preparedAccount) (accountResult, error) {
	windowStart, err := golem.DateFromTime(windowStartOf(prepared.fetchedAt, prepared.windowDays))
	if err != nil {
		return accountResult{}, err
	}
	fetch := RecordFetch{
		Records:         prepared.mapped.records,
		Unmapped:        prepared.mapped.unmappedRecords,
		UnmappedPending: prepared.mapped.unmappedPending,
		ObservedAt:      prepared.fetchedAt,
		WindowStart:     golem.Null[golem.Date]{Value: windowStart, Valid: true},
	}
	ingest, err := IngestRecords(ctx, system, run.userID, prepared.account.id, fetch)
	if err != nil {
		return accountResult{}, err
	}
	if err := countIngested(ctx, system, run, ingest.Inserted); err != nil {
		return accountResult{}, err
	}
	if err := recordBalances(ctx, system, run, prepared.account, prepared.mapped, prepared.fetchedAt); err != nil {
		return accountResult{}, err
	}
	if err := markFetchedUnderSession(ctx, system, prepared.account); err != nil {
		return accountResult{}, err
	}
	return accountResult{ingested: ingest.Inserted, skipped: prepared.mapped.skipped}, nil
}

// failedAccount turns a bank error into a failed accountResult, or returns the context error when
// the context ended, since that is not the bank's failure.
func failedAccount(ctx context.Context, err error) (accountResult, error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return accountResult{}, ctxErr
	}
	return accountResult{failure: classifyBankError(err)}, nil
}

// fetchedAccount is the raw bank data of one account: transaction entries, balance entries and the
// window in days they cover.
type fetchedAccount struct {
	transactions []enablebanking.TransactionEntry
	balances     []enablebanking.BalanceEntry
	windowDays   int
}

// fetchAccountData fetches an account's transactions, using the first window the bank accepts, and
// then its balances. It returns the first bank error.
func fetchAccountData(ctx context.Context, client *enablebanking.Client, account syncAccountRef, now time.Time) (fetchedAccount, error) {
	transactions, windowDays, err := fetchTransactions(ctx, client, account, now)
	if err != nil {
		return fetchedAccount{}, err
	}
	balances, err := client.GetBalances(ctx, account.externalID)
	if err != nil {
		return fetchedAccount{}, err
	}
	return fetchedAccount{transactions: transactions, balances: balances.Balances, windowDays: windowDays}, nil
}

// fetchTransactions requests the account's transactions over each of its windows in order, moving
// to the next, shorter one only when the bank refuses the period. The last window is always the
// one whose result is returned. It returns the entries and the number of days that were fetched.
func fetchTransactions(ctx context.Context, client *enablebanking.Client, account syncAccountRef, now time.Time) ([]enablebanking.TransactionEntry, int, error) {
	windows := account.windowDays
	shortest := windows[len(windows)-1]
	for _, days := range windows[:len(windows)-1] {
		entries, err := transactionsOfLastDays(ctx, client, account, now, days)
		if !rangeRejected(err) {
			return entries, days, err
		}
	}
	entries, err := transactionsOfLastDays(ctx, client, account, now, shortest)
	return entries, shortest, err
}

// transactionsOfLastDays requests the account's transactions starting days before now.
func transactionsOfLastDays(ctx context.Context, client *enablebanking.Client, account syncAccountRef, now time.Time, days int) ([]enablebanking.TransactionEntry, error) {
	return client.GetTransactions(ctx, account.externalID, windowStartOf(now, days).Format(dateLayout))
}

// windowStartOf returns the start of a window reaching days back from now, in UTC.
func windowStartOf(now time.Time, days int) time.Time {
	return now.UTC().AddDate(0, 0, -days)
}

// markFetchedUnderSession records, for a first fetch, the session the account was fetched under,
// so later fetches resume instead of starting over. It does nothing for other fetches.
func markFetchedUnderSession(ctx context.Context, system System[Principal], account syncAccountRef) error {
	if !account.firstFetch {
		return nil
	}
	_, err := system.Accounts.Update(ctx, Accounts.ByID.Value(account.id), Accounts.Update(Accounts.FetchedSessionID.Set(account.sessionID)))
	return err
}

// rangeRejected reports whether the bank refused the requested transaction period.
func rangeRejected(err error) bool {
	var apiErr *enablebanking.APIError
	return errors.As(err, &apiErr) && apiErr.PeriodRefused()
}

// mappedAccount is an account's bank data converted to ledger lines and balances, with the number
// of entries that could not be mapped (unmappedRecords), how many of those might have been pending
// (unmappedPending), and the number of entries skipped in all.
type mappedAccount struct {
	records         []banking.MappedRecord
	unmappedRecords int32
	unmappedPending int32
	balances        []banking.MappedBalance
	skipped         int32
}

// mapAccountData maps every transaction and balance entry, counting entries that fail to map as
// skipped instead of failing. It returns errAccountUnmappable, together with the partial result,
// when transactions were fetched but none could be read, or when entries were fetched but nothing
// could be read at all. Mapped balances are dated fetchedOn whatever date the bank gave, so a
// refetch on the same day replaces that day's balance of the type.
func mapAccountData(fetched fetchedAccount, fetchedOn golem.Date) (mappedAccount, error) {
	var mapped mappedAccount
	for _, entry := range fetched.transactions {
		record, err := banking.MapRecord(entry)
		if err != nil {
			mapped.unmappedRecords++
			if banking.MayBePending(entry) {
				mapped.unmappedPending++
			}
			mapped.skipped++
			continue
		}
		mapped.records = append(mapped.records, record)
	}
	for _, entry := range fetched.balances {
		balance, err := banking.MapBalance(entry, fetchedOn)
		if err != nil {
			mapped.skipped++
			continue
		}
		mapped.balances = append(mapped.balances, balance)
	}
	noLineRead := len(fetched.transactions) > 0 && len(mapped.records) == 0
	nothingRead := len(fetched.transactions)+len(fetched.balances) > 0 && len(mapped.records)+len(mapped.balances) == 0
	if noLineRead || nothingRead {
		return mapped, errAccountUnmappable
	}
	return mapped, nil
}

// countIngested adds the number of new lines to the run's counter. It fails with
// errSyncRunSuperseded when the run is no longer running.
func countIngested(ctx context.Context, system System[Principal], run syncRun, created int32) error {
	if created == 0 {
		return nil
	}
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		updated, err := tx.SyncRuns.UpdateMany(ctx, runIsRunning(run.id),
			SyncRuns.UpdateMany(SyncRuns.TransactionsIngested.Increment(created)))
		if err != nil {
			return err
		}
		if updated == 0 {
			return errSyncRunSuperseded
		}
		return nil
	}, golem.RetryConflicts(syncConflictRetries))
}

// recordBalances stores the account's mapped balances, adds the skipped entries to the run when
// some balances were read, and backfills the account's currency, in one retried transaction.
func recordBalances(ctx context.Context, system System[Principal], run syncRun, account syncAccountRef, mapped mappedAccount, fetchedAt time.Time) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		for _, balance := range mapped.balances {
			if err := upsertBalance(ctx, tx, run.userID, account.id, balance, fetchedAt); err != nil {
				return err
			}
		}
		if len(mapped.balances) > 0 && mapped.skipped > 0 {
			if _, err := tx.SyncRuns.UpdateMany(ctx, runIsRunning(run.id),
				SyncRuns.UpdateMany(SyncRuns.EntriesSkipped.Increment(mapped.skipped))); err != nil {
				return err
			}
		}
		return backfillCurrency(ctx, tx, account, mapped)
	}, golem.RetryConflicts(syncConflictRetries))
}

// FetchedBalance is a mapped bank balance together with the time it was fetched.
type FetchedBalance struct {
	banking.MappedBalance
	FetchedAt time.Time
}

// RecordBalances takes the system handle, so only trusted server code can call it. It stores
// balances of one account of a user, each as the balance of its type and date, replacing an
// earlier one for the same type and date. It runs in a retried transaction and fails with the
// store error.
func RecordBalances(ctx context.Context, system System[Principal], userID, accountID golem.UUID, balances []FetchedBalance) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		for _, balance := range balances {
			if err := upsertBalance(ctx, tx, userID, accountID, balance.MappedBalance, balance.FetchedAt); err != nil {
				return err
			}
		}
		return nil
	}, golem.RetryConflicts(syncConflictRetries))
}

// upsertBalance stores a balance for the account, keyed by balance type and as-of date, creating
// it or refreshing its amount, currency and fetch time.
func upsertBalance(ctx context.Context, tx *SystemTx[Principal], userID, accountID golem.UUID, balance banking.MappedBalance, fetchedAt time.Time) error {
	_, err := tx.Balances.Upsert(ctx,
		Balances.AccountID_BalanceType_AsOf.Value(accountID, balance.Type, balance.AsOf),
		Balances.Create(
			Balances.UserID.Create(userID),
			Balances.AccountID.Create(accountID),
			Balances.BalanceType.Create(balance.Type),
			Balances.AsOf.Create(balance.AsOf),
			Balances.Amount.Create(balance.Amount),
			Balances.Currency.Create(balance.Currency),
			Balances.FetchedAt.Create(fetchedAt),
		),
		Balances.Update(
			Balances.Amount.Set(balance.Amount),
			Balances.Currency.Set(balance.Currency),
			Balances.FetchedAt.Set(fetchedAt),
		),
	)
	return err
}

// backfillCurrency sets the account's currency from fetched data when the account does not have a
// usable one. It picks the currency of the balances, then the most common currency of the lines,
// and leaves the account unchanged when none can be chosen.
func backfillCurrency(ctx context.Context, tx *SystemTx[Principal], account syncAccountRef, mapped mappedAccount) error {
	if banking.IsUsableCurrency(account.currency) {
		return nil
	}
	balanceCurrencies := make([]string, len(mapped.balances))
	for i, balance := range mapped.balances {
		balanceCurrencies[i] = balance.Currency
	}
	recordCurrencies := make([]string, len(mapped.records))
	for i, record := range mapped.records {
		recordCurrencies[i] = record.Currency
	}
	currency, chosen := banking.ChooseAccountCurrency(balanceCurrencies, mostFrequentFirst(recordCurrencies))
	if !chosen {
		return nil
	}
	_, err := tx.Accounts.Update(ctx, Accounts.ByID.Value(account.id), Accounts.Update(Accounts.Currency.Set(currency)))
	return err
}

// mostFrequentFirst returns the distinct values ordered by how often they occur, most frequent
// first, ties in first-seen order.
func mostFrequentFirst(values []string) []string {
	counts := make(map[string]int, len(values))
	var distinct []string
	for _, value := range values {
		if counts[value] == 0 {
			distinct = append(distinct, value)
		}
		counts[value]++
	}
	sort.SliceStable(distinct, func(i, j int) bool { return counts[distinct[i]] > counts[distinct[j]] })
	return distinct
}

// syncTally accumulates the outcome of a run across its sessions: accounts synced and failed,
// entries skipped, sessions skipped for lack of budget, the failures, the unattended charges
// taken, which sessions the bank was called for, and which sessions the bank ended.
type syncTally struct {
	synced        int32
	failed        int32
	skipped       int32
	budgetSkipped int
	failures      []accountFailure
	charges       []unattendedCharge
	calledBank    map[golem.UUID]bool
	endedSessions map[golem.UUID]bool
}

// sessionEnded reports whether the bank ended the session during this run.
func (t syncTally) sessionEnded(sessionID golem.UUID) bool {
	return t.endedSessions[sessionID]
}

// bankCalled notes that the bank was called for the session.
func (t *syncTally) bankCalled(sessionID golem.UUID) {
	if t.calledBank == nil {
		t.calledBank = map[golem.UUID]bool{}
	}
	t.calledBank[sessionID] = true
}

// chargesWithoutBankCalls returns the unattended charges of sessions for which no bank call was
// made, which are refunded when the attempt will be repeated.
func (t syncTally) chargesWithoutBankCalls() []unattendedCharge {
	var uncalled []unattendedCharge
	for _, charge := range t.charges {
		if !t.calledBank[charge.sessionID] {
			uncalled = append(uncalled, charge)
		}
	}
	return uncalled
}

// accountFailure is a bankFailure with the account and bank it happened to.
type accountFailure struct {
	accountID golem.UUID
	bankName  string
	*bankFailure
}

// record adds one account's result: skipped entries are counted, a result without a failure counts
// as synced, and a failed one counts as failed, is kept in failures and marks the session as ended
// when the bank said so.
func (t *syncTally) record(session syncSessionRef, account syncAccountRef, result accountResult) {
	t.skipped += result.skipped
	if result.failure == nil {
		t.synced++
		return
	}
	t.failed++
	if result.failure.sessionEnded {
		if t.endedSessions == nil {
			t.endedSessions = map[golem.UUID]bool{}
		}
		t.endedSessions[session.id] = true
	}
	t.failures = append(t.failures, accountFailure{accountID: account.id, bankName: session.bank.Name, bankFailure: result.failure})
}

// logFailures logs a warning for each failed account with the failure kind and the bank's
// response.
func (t syncTally) logFailures(ctx context.Context, log *slog.Logger, run syncRun) {
	for _, failure := range t.failures {
		log.WarnContext(ctx, "sync account failed",
			"run_id", run.id.String(), "account_id", failure.accountID.String(), "bank", failure.bankName,
			"failure", failure.kind.String(), "error", failure.err.Error(), "bank_response", failure.bankResponse(run.psu))
	}
}

// syncConclusion is how a run ends: its status, error code and cause.
type syncConclusion struct {
	status    SyncStatus
	errorCode string
	cause     error
}

// conclusion decides how the run ends from the tally, and whether the job should be retried
// instead. No failures, skips or budget skips succeeds. If any account synced the run is partial
// (partialConclusion). With nothing synced, only budget skips fail it with codeBudgetExhausted;
// any transient failure retries; a bank daily limit retries after the longest wait asked for;
// accounts that were all access-denied or all missing user headers fail with codeBankAccessDenied
// or codePSUIncomplete; anything else fails with codeBankError. When it asks for a retry the
// status is not set.
func (t syncTally) conclusion() (syncConclusion, bool) {
	cause := t.failureCause()
	switch {
	case t.failed == 0 && t.budgetSkipped == 0 && t.skipped == 0:
		return syncConclusion{status: SyncSucceeded}, false
	case t.synced > 0:
		return t.partialConclusion(cause), false
	case t.failed == 0:
		return syncConclusion{status: SyncFailed, errorCode: codeBudgetExhausted, cause: errBudgetSkipped}, false
	case t.hasFailure(failureTransient):
		return syncConclusion{cause: cause}, true
	case t.hasFailure(failureBankDailyLimit):
		return syncConclusion{cause: queue.RetryIn(t.bankDailyLimitWait(), errors.Join(errBankDailyLimit, cause))}, true
	case t.allFailures(failureAccessDenied):
		return syncConclusion{status: SyncFailed, errorCode: codeBankAccessDenied, cause: cause}, false
	case t.allFailures(failurePSUHeadersIncomplete):
		return syncConclusion{status: SyncFailed, errorCode: codePSUIncomplete, cause: cause}, false
	default:
		return syncConclusion{status: SyncFailed, errorCode: codeBankError, cause: cause}, false
	}
}

// partialConclusion builds the partial conclusion with the most specific code: the bank's daily
// limit, incomplete user headers, an exhausted budget, or skipped entries when nothing failed;
// with none of these the run is partial without a code.
func (t syncTally) partialConclusion(cause error) syncConclusion {
	switch {
	case t.hasFailure(failureBankDailyLimit):
		return syncConclusion{status: SyncPartial, errorCode: codeBankDailyLimit, cause: errors.Join(cause, t.skippedCause())}
	case t.hasFailure(failurePSUHeadersIncomplete):
		return syncConclusion{status: SyncPartial, errorCode: codePSUIncomplete, cause: errors.Join(cause, t.skippedCause())}
	case t.budgetSkipped > 0:
		return syncConclusion{status: SyncPartial, errorCode: codeBudgetExhausted, cause: errors.Join(errBudgetSkipped, t.skippedCause(), cause)}
	case t.failed == 0 && t.skipped > 0:
		return syncConclusion{status: SyncPartial, errorCode: codeEntriesSkipped, cause: errors.Join(errEntriesSkipped, cause)}
	default:
		return syncConclusion{status: SyncPartial, cause: errors.Join(cause, t.skippedCause())}
	}
}

// bankDailyLimitWait returns how long to wait after a bank's daily limit: bankDailyLimitDelay or
// the longest delay a bank asked for, whichever is greater.
func (t syncTally) bankDailyLimitWait() time.Duration {
	wait := bankDailyLimitDelay
	for _, failure := range t.failures {
		if failure.kind == failureBankDailyLimit {
			wait = max(wait, failure.retryAfter)
		}
	}
	return wait
}

// skippedCause returns errEntriesSkipped when entries were skipped, otherwise nil.
func (t syncTally) skippedCause() error {
	if t.skipped == 0 {
		return nil
	}
	return errEntriesSkipped
}

// failureCause joins the errors of all failures.
func (t syncTally) failureCause() error {
	causes := make([]error, len(t.failures))
	for i, failure := range t.failures {
		causes[i] = failure.err
	}
	return errors.Join(causes...)
}

// hasFailure reports whether any account failed with the kind.
func (t syncTally) hasFailure(kind failureKind) bool {
	for _, failure := range t.failures {
		if failure.kind == kind {
			return true
		}
	}
	return false
}

// allFailures reports whether every failure is of the kind; it is true when there are none.
func (t syncTally) allFailures(kind failureKind) bool {
	for _, failure := range t.failures {
		if failure.kind != kind {
			return false
		}
	}
	return true
}

// concludeSync logs the tally's failures and ends the run. When the tally asks for a retry it
// returns the cause for the queue to retry, leaving the run running. Otherwise it records the
// conclusion (finishSyncRun) and returns the queue result for it.
func concludeSync(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, tally syncTally) error {
	tally.logFailures(ctx, deps.Log, run)
	conclusion, retry := tally.conclusion()
	conclusion.log(ctx, deps.Log, run, retry)
	if retry {
		return conclusion.cause
	}
	if err := finishSyncRun(ctx, system, deps, run, tally, conclusion); err != nil {
		return err
	}
	return conclusion.queueResult()
}

// concludeWithoutBank ends the run as failed with code and cause without any bank having been
// called, and returns the matching queue result.
func concludeWithoutBank(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, code string, cause error) error {
	conclusion := syncConclusion{status: SyncFailed, errorCode: code, cause: cause}
	conclusion.log(ctx, deps.Log, run, false)
	if err := finishSyncRun(ctx, system, deps, run, syncTally{}, conclusion); err != nil {
		return err
	}
	return conclusion.queueResult()
}

// log writes the conclusion and its cause to the log; it does nothing for a clean success.
func (c syncConclusion) log(ctx context.Context, log *slog.Logger, run syncRun, retry bool) {
	if c.cause == nil {
		return
	}
	log.InfoContext(ctx, "sync run concluded",
		"run_id", run.id.String(), "status", string(c.status), "error_code", c.errorCode, "retry", retry, "cause", c.cause.Error())
}

// queueResult is what the handler returns to the queue: nil for success, and for a partial or
// failed run a completed-with error carrying the code, so the job is finished and not retried.
func (c syncConclusion) queueResult() error {
	switch c.status {
	case SyncSucceeded:
		return nil
	case SyncPartial:
		return queue.CompletedWith(codePartial, c.cause)
	default:
		return queue.CompletedWith(c.errorCode, c.cause)
	}
}

// finishSyncRun saves a finished run. For a run that kept data (succeeded or partial) it first
// regroups the user's ledger, then in one retried transaction records the conclusion and queues
// payee identification for the user. For a failed run it only records the conclusion.
func finishSyncRun(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, tally syncTally, conclusion syncConclusion) error {
	if conclusion.keepsIngestedData() {
		if _, err := RegroupLedger(ctx, system, run.userID); err != nil {
			return err
		}
	}
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		if err := recordConclusion(ctx, tx, deps, run, tally, conclusion); err != nil {
			return err
		}
		if !conclusion.keepsIngestedData() {
			return nil
		}
		return RefreshDerivedData(ctx, tx, run.userID)
	}, golem.RetryConflicts(syncConflictRetries))
}

// keepsIngestedData reports whether the run stored data worth organising: it succeeded or was
// partial.
func (c syncConclusion) keepsIngestedData() bool {
	return c.status == SyncSucceeded || c.status == SyncPartial
}

// recordConclusion writes the final status, finish time, counts and error code on the running run
// and clears its headers. It fails with errSyncRunSuperseded when the run is no longer running.
func recordConclusion(ctx context.Context, tx *SystemTx[Principal], deps Dependencies, run syncRun, tally syncTally, conclusion syncConclusion) error {
	errorCode := SyncRuns.ErrorCode.Null()
	if conclusion.errorCode != "" {
		errorCode = SyncRuns.ErrorCode.Set(conclusion.errorCode)
	}
	updated, err := tx.SyncRuns.UpdateMany(ctx, runIsRunning(run.id), SyncRuns.UpdateMany(
		SyncRuns.Status.Set(conclusion.status),
		SyncRuns.FinishedAt.Set(deps.Now()),
		SyncRuns.AccountsSynced.Set(tally.synced),
		SyncRuns.AccountsFailed.Set(tally.failed),
		SyncRuns.EntriesSkipped.Set(tally.skipped),
		errorCode,
		SyncRuns.PSUHeaders.Null(),
	))
	if err != nil {
		return err
	}
	if updated == 0 {
		return errSyncRunSuperseded
	}
	return nil
}

// RefreshDerivedData queues the work that derives data from a user's lines after a sync, currently
// payee identification, as part of tx.
func RefreshDerivedData(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	return EnqueuePayeeIdentification(ctx, tx, userID)
}

// MarkSyncFailed is called by the system when a sync job has failed for good, after its attempts
// ran out or a terminal error. In tx it marks the job's run, if still queued or running, as failed
// with the finish time, keeping the code a retry recorded or else the failure's code, and clears
// its headers. A run that was running may already have saved lines, so regrouping and derived data
// are queued for its user. It does nothing when the run is already finished.
func MarkSyncFailed(ctx context.Context, tx *SystemTx[Principal], failure queue.Failure[SyncPayload]) error {
	deps, err := installed()
	if err != nil {
		return err
	}
	unfinished := runOfJob(failure.ID).And(SyncRuns.Status.In(SyncQueued, SyncRunning))
	run, found, err := tx.SyncRuns.FindFirst(ctx, SyncRuns.Where(unfinished), SyncRuns.Select(SyncRuns.UserID, SyncRuns.Status, SyncRuns.ErrorCode))
	if err != nil || !found {
		return err
	}
	code, retryCauseRecorded := golem.Value(run, SyncRuns.ErrorCode).Get()
	if !retryCauseRecorded {
		code = string(failure.Code)
	}
	if _, err = tx.SyncRuns.UpdateMany(ctx, unfinished,
		SyncRuns.UpdateMany(
			SyncRuns.Status.Set(SyncFailed),
			SyncRuns.FinishedAt.Set(deps.Now()),
			SyncRuns.ErrorCode.Set(code),
			SyncRuns.PSUHeaders.Null(),
		),
	); err != nil {
		return err
	}
	return regroupSavedLines(ctx, tx, run)
}

// regroupSavedLines queues a ledger regroup and the derived-data refresh for the run's user when
// the run was running, since it may have saved lines. It fails with errIncompleteRow when a column
// is missing.
func regroupSavedLines(ctx context.Context, tx *SystemTx[Principal], run golem.Row[SyncRun]) error {
	userID, hasUser := golem.Value(run, SyncRuns.UserID).Get()
	status, hasStatus := golem.Value(run, SyncRuns.Status).Get()
	if !hasUser || !hasStatus {
		return errIncompleteRow
	}
	if status != SyncRunning {
		return nil
	}
	if err := enqueueRegroup(ctx, tx, userID, 0); err != nil {
		return err
	}
	return RefreshDerivedData(ctx, tx, userID)
}

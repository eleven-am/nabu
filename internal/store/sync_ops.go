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

type jobEnqueuer interface {
	Enqueue(ctx context.Context, pending queue.Pending) (queue.JobID, error)
}

type syncRunStore interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[SyncRun]) (golem.Row[SyncRun], bool, error)
	Create(ctx context.Context, input SyncRunCreateInput, projection ...golem.Projection[SyncRun]) (golem.Row[SyncRun], error)
}

func syncRunReturned() golem.Projection[SyncRun] {
	return SyncRuns.Select(
		SyncRuns.ID, SyncRuns.Trigger, SyncRuns.Status, SyncRuns.RequestedAt, SyncRuns.StartedAt, SyncRuns.FinishedAt,
		SyncRuns.AccountsSynced, SyncRuns.AccountsFailed, SyncRuns.TransactionsIngested, SyncRuns.EntriesSkipped, SyncRuns.ErrorCode,
	)
}

func syncDedupeKey(userID golem.UUID) string {
	return syncDedupePrefix + userID.String()
}

func (payload SyncPayload) exclusiveKey() string {
	return syncDedupePrefix + payload.UserID
}

type SyncRetry struct {
	Attempts int
	Timeout  time.Duration
	Backoff  queue.Backoff
}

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

type presentUserKey struct{}

func WithPresentUser(ctx context.Context, headers enablebanking.PSUHeaders) context.Context {
	return context.WithValue(ctx, presentUserKey{}, headers)
}

func presentUserOf(ctx context.Context) enablebanking.PSUHeaders {
	headers, _ := ctx.Value(presentUserKey{}).(enablebanking.PSUHeaders)
	return headers
}

type syncAdmission struct {
	state       SyncAvailabilityState
	availableAt *time.Time
	psu         enablebanking.PSUHeaders
}

type presence struct {
	psu          enablebanking.PSUHeaders
	requirements map[enablebanking.ASPSP]bankPSURequirement
}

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
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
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

func joinOrEnqueueSyncRun(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, userID golem.UUID, scope syncScope, psu enablebanking.PSUHeaders) (golem.Row[SyncRun], error) {
	if scope.oneBank {
		queued, found, err := queuedFullSync(ctx, tx.SyncRuns, deps)
		if err != nil || found {
			return queued, err
		}
	}
	return enqueueSyncRun(ctx, tx, tx.SyncRuns, deps, userID, TriggerManual, scope, psu)
}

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

func cooledDownAfter(last time.Time, deps Dependencies, now time.Time) syncAdmission {
	availableAt := last.Add(deps.Policy.ManualCooldown)
	if now.Before(availableAt) {
		return syncAdmission{state: SyncAvailabilityCooldown, availableAt: &availableAt}
	}
	return syncAdmission{state: SyncAvailable}
}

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

func unattendedBudgetLeft(today golem.Date, perDay int) golem.Predicate[BankSession] {
	return BankSessions.UnattendedAccessDay.IsNull().
		Or(BankSessions.UnattendedAccessDay.Ne(today)).
		Or(BankSessions.UnattendedAccessCount.LT(int32(perDay)))
}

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

func encodePSUHeaders(psu enablebanking.PSUHeaders) (string, error) {
	encoded, err := json.Marshal(psu)
	if err != nil {
		return "", fmt.Errorf("encode PSU headers: %w", err)
	}
	return string(encoded), nil
}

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

func runOfJob(jobID queue.JobID) golem.Predicate[SyncRun] {
	return SyncRuns.JobID.Compare(golem.DefaultComparison()).Eq(string(jobID))
}

func runIsRunning(id golem.UUID) golem.Predicate[SyncRun] {
	return SyncRuns.ID.Eq(id).And(SyncRuns.Status.Eq(SyncRunning))
}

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

type syncRun struct {
	id            golem.UUID
	userID        golem.UUID
	trigger       SyncTrigger
	psu           enablebanking.PSUHeaders
	startedAt     golem.Null[time.Time]
	skippedBefore int32
	resuming      bool
}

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

func syncAndConclude(ctx context.Context, system System[Principal], deps Dependencies, clients bankClients, run syncRun, sessions []syncSessionRef, tally *syncTally) error {
	for _, session := range sessions {
		if err := syncSession(ctx, system, deps, clients, run, session, tally); err != nil {
			return err
		}
	}
	return concludeSync(ctx, system, deps, run, *tally)
}

func attemptWillRepeat(job queue.Job[SyncPayload], outcome error) bool {
	classified := queue.Classify(outcome)
	return classified.Resolution == queue.ResolutionRetry && (classified.Uncounted || job.Attempt < job.MaxAttempts)
}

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

func (r syncRun) resumed() syncRun {
	r.psu = nil
	r.resuming = true
	return r
}

func isSealingFailure(err error) bool {
	return errors.Is(err, secrets.ErrOpenFailed) || errors.Is(err, secrets.ErrUnsupportedVersion)
}

type syncSessionRef struct {
	id   golem.UUID
	bank enablebanking.ASPSP
}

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

type sessionAccess struct {
	psuHeaders enablebanking.PSUHeaders
	charged    bool
}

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

type bankPSURequirement struct {
	headers []string
	known   bool
}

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

func sessionCharged(psu enablebanking.PSUHeaders, requirement bankPSURequirement) bool {
	return !psu.Captured() || !requirement.known || !psu.Covers(requirement.headers)
}

func rateLimitDelay(failure *bankFailure) time.Duration {
	if failure.retryAfter > 0 {
		return failure.retryAfter
	}
	return defaultRateLimitDelay
}

type unattendedCharge struct {
	sessionID golem.UUID
	day       golem.Date
}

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

func setUnattendedAccessUsed(ctx context.Context, tx *SystemTx[Principal], sessionID golem.UUID, day golem.Date, used int32) error {
	_, err := tx.BankSessions.Update(ctx, BankSessions.ByID.Value(sessionID), BankSessions.Update(
		BankSessions.UnattendedAccessDay.Set(day),
		BankSessions.UnattendedAccessCount.Set(used),
	))
	return err
}

var transactionWindowDays = []int{730, 180, 90}

const (
	resumeMaxDays     = 180
	resumeOverlapDays = 30
)

type syncAccountRef struct {
	id          golem.UUID
	sessionID   golem.UUID
	externalID  string
	currency    string
	accountType string
	firstFetch  bool
	windowDays  []int
}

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

type failureKind int

const (
	failureTransient failureKind = iota
	failureRateLimited
	failureBankDailyLimit
	failureAccessDenied
	failurePSUHeadersIncomplete
	failurePermanent
)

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

type bankFailure struct {
	kind         failureKind
	retryAfter   time.Duration
	sessionEnded bool
	err          error
}

func (f *bankFailure) endsSessionFetching() bool {
	return f.sessionEnded || f.kind == failureBankDailyLimit
}

func (f *bankFailure) bankResponse(sent enablebanking.PSUHeaders) string {
	var apiErr *enablebanking.APIError
	if !errors.As(f.err, &apiErr) {
		return ""
	}
	return sent.Redact(apiErr.Body())
}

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

type accountResult struct {
	ingested int32
	skipped  int32
	failure  *bankFailure
}

type preparedAccount struct {
	account    syncAccountRef
	mapped     mappedAccount
	fetchedAt  time.Time
	windowDays int
}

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

func failedAccount(ctx context.Context, err error) (accountResult, error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return accountResult{}, ctxErr
	}
	return accountResult{failure: classifyBankError(err)}, nil
}

type fetchedAccount struct {
	transactions []enablebanking.TransactionEntry
	balances     []enablebanking.BalanceEntry
	windowDays   int
}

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

func transactionsOfLastDays(ctx context.Context, client *enablebanking.Client, account syncAccountRef, now time.Time, days int) ([]enablebanking.TransactionEntry, error) {
	return client.GetTransactions(ctx, account.externalID, windowStartOf(now, days).Format(dateLayout))
}

func windowStartOf(now time.Time, days int) time.Time {
	return now.UTC().AddDate(0, 0, -days)
}

func markFetchedUnderSession(ctx context.Context, system System[Principal], account syncAccountRef) error {
	if !account.firstFetch {
		return nil
	}
	_, err := system.Accounts.Update(ctx, Accounts.ByID.Value(account.id), Accounts.Update(Accounts.FetchedSessionID.Set(account.sessionID)))
	return err
}

func rangeRejected(err error) bool {
	var apiErr *enablebanking.APIError
	return errors.As(err, &apiErr) && apiErr.PeriodRefused()
}

type mappedAccount struct {
	records         []banking.MappedRecord
	unmappedRecords int32
	unmappedPending int32
	balances        []banking.MappedBalance
	skipped         int32
}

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

type FetchedBalance struct {
	banking.MappedBalance
	FetchedAt time.Time
}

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

func (t syncTally) sessionEnded(sessionID golem.UUID) bool {
	return t.endedSessions[sessionID]
}

func (t *syncTally) bankCalled(sessionID golem.UUID) {
	if t.calledBank == nil {
		t.calledBank = map[golem.UUID]bool{}
	}
	t.calledBank[sessionID] = true
}

func (t syncTally) chargesWithoutBankCalls() []unattendedCharge {
	var uncalled []unattendedCharge
	for _, charge := range t.charges {
		if !t.calledBank[charge.sessionID] {
			uncalled = append(uncalled, charge)
		}
	}
	return uncalled
}

type accountFailure struct {
	accountID golem.UUID
	bankName  string
	*bankFailure
}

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

func (t syncTally) logFailures(ctx context.Context, log *slog.Logger, run syncRun) {
	for _, failure := range t.failures {
		log.WarnContext(ctx, "sync account failed",
			"run_id", run.id.String(), "account_id", failure.accountID.String(), "bank", failure.bankName,
			"failure", failure.kind.String(), "error", failure.err.Error(), "bank_response", failure.bankResponse(run.psu))
	}
}

type syncConclusion struct {
	status    SyncStatus
	errorCode string
	cause     error
}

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

func (t syncTally) bankDailyLimitWait() time.Duration {
	wait := bankDailyLimitDelay
	for _, failure := range t.failures {
		if failure.kind == failureBankDailyLimit {
			wait = max(wait, failure.retryAfter)
		}
	}
	return wait
}

func (t syncTally) skippedCause() error {
	if t.skipped == 0 {
		return nil
	}
	return errEntriesSkipped
}

func (t syncTally) failureCause() error {
	causes := make([]error, len(t.failures))
	for i, failure := range t.failures {
		causes[i] = failure.err
	}
	return errors.Join(causes...)
}

func (t syncTally) hasFailure(kind failureKind) bool {
	for _, failure := range t.failures {
		if failure.kind == kind {
			return true
		}
	}
	return false
}

func (t syncTally) allFailures(kind failureKind) bool {
	for _, failure := range t.failures {
		if failure.kind != kind {
			return false
		}
	}
	return true
}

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

func concludeWithoutBank(ctx context.Context, system System[Principal], deps Dependencies, run syncRun, code string, cause error) error {
	conclusion := syncConclusion{status: SyncFailed, errorCode: code, cause: cause}
	conclusion.log(ctx, deps.Log, run, false)
	if err := finishSyncRun(ctx, system, deps, run, syncTally{}, conclusion); err != nil {
		return err
	}
	return conclusion.queueResult()
}

func (c syncConclusion) log(ctx context.Context, log *slog.Logger, run syncRun, retry bool) {
	if c.cause == nil {
		return
	}
	log.InfoContext(ctx, "sync run concluded",
		"run_id", run.id.String(), "status", string(c.status), "error_code", c.errorCode, "retry", retry, "cause", c.cause.Error())
}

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

func (c syncConclusion) keepsIngestedData() bool {
	return c.status == SyncSucceeded || c.status == SyncPartial
}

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

func RefreshDerivedData(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	return EnqueuePayeeIdentification(ctx, tx, userID)
}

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

func regroupSavedLines(ctx context.Context, tx *SystemTx[Principal], run golem.Row[SyncRun]) error {
	userID, hasUser := golem.Value(run, SyncRuns.UserID).Get()
	status, hasStatus := golem.Value(run, SyncRuns.Status).Get()
	if !hasUser || !hasStatus {
		return errIncompleteRow
	}
	if status != SyncRunning {
		return nil
	}
	if err := enqueueRegroup(ctx, tx, userID); err != nil {
		return err
	}
	return RefreshDerivedData(ctx, tx, userID)
}

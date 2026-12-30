package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// SyncTrigger says what started a SyncRun.
type SyncTrigger string

const (
	// TriggerManual is a sync the user asked for.
	TriggerManual SyncTrigger = "manual"
	// TriggerScheduled is a sync started by the recurring schedule while the user is away.
	TriggerScheduled SyncTrigger = "scheduled"
	// TriggerConnection is the first sync after a bank was connected.
	TriggerConnection SyncTrigger = "connection"
)

// GolemEnum declares the GraphQL values of SyncTrigger.
func (SyncTrigger) GolemEnum() golem.EnumSpec[SyncTrigger] {
	return golem.DefineEnum(
		golem.EnumValue(TriggerManual, golem.GraphQLValue("manual")),
		golem.EnumValue(TriggerScheduled, golem.GraphQLValue("scheduled")),
		golem.EnumValue(TriggerConnection, golem.GraphQLValue("connection")),
	)
}

// SyncStatus is the progress of a SyncRun.
type SyncStatus string

const (
	// SyncQueued is a run waiting for a worker.
	SyncQueued SyncStatus = "queued"
	// SyncRunning is a run a worker has picked up.
	SyncRunning SyncStatus = "running"
	// SyncSucceeded is a run that read every account without failures.
	SyncSucceeded SyncStatus = "succeeded"
	// SyncPartial is a run that did some of its work but stopped short, for example at a bank's daily limit, or skipped lines it could not read.
	SyncPartial SyncStatus = "partial"
	// SyncFailed is a run that ended in an error, such as a refused bank access, before finishing its work.
	SyncFailed SyncStatus = "failed"
)

// GolemEnum declares the GraphQL values of SyncStatus.
func (SyncStatus) GolemEnum() golem.EnumSpec[SyncStatus] {
	return golem.DefineEnum(
		golem.EnumValue(SyncQueued, golem.GraphQLValue("queued")),
		golem.EnumValue(SyncRunning, golem.GraphQLValue("running")),
		golem.EnumValue(SyncSucceeded, golem.GraphQLValue("succeeded")),
		golem.EnumValue(SyncPartial, golem.GraphQLValue("partial")),
		golem.EnumValue(SyncFailed, golem.GraphQLValue("failed")),
	)
}

// SyncRun is one attempt to fetch a user's accounts, balances and transactions from their banks. It is created queued, picked up by a background worker, and finished with counts and, on failure, an error code. Runs are kept as the user's sync history until PurgeOldSyncRuns removes old ones.
type SyncRun struct {
	_ struct{} `golem:"model;id=nabu.SyncRun;table=sync_runs;graphql=SyncRun"`
	_ struct{} `golem:"index=idx_sync_runs_user_requested(user_id,requested_at)"`

	// ID identifies this sync run.
	ID golem.UUID `db:"id" golem:"id=nabu.SyncRun.ID;pk;default=uuid"`
	// UserID is the user whose banks are synced.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// JobID is the background job that executes the run; unique.
	JobID string `db:"job_id" golem:"unique;internal;immutable;type=varchar(64)"`
	// Trigger is what started the run.
	Trigger SyncTrigger `db:"trigger" golem:"immutable"`
	// Status is the run's progress.
	Status SyncStatus `db:"status" golem:"default=queued"`
	// RequestedAt is when the run was queued.
	RequestedAt time.Time `db:"requested_at" golem:"default=now;immutable"`
	// StartedAt is when a worker began the run; null while queued.
	StartedAt golem.Null[time.Time] `db:"started_at"`
	// FinishedAt is when the run ended; null until it does.
	FinishedAt golem.Null[time.Time] `db:"finished_at"`
	// AccountsSynced is how many accounts were read successfully.
	AccountsSynced int32 `db:"accounts_synced" golem:"default=0"`
	// AccountsFailed is how many accounts could not be read.
	AccountsFailed int32 `db:"accounts_failed" golem:"default=0"`
	// TransactionsIngested is how many bank lines were stored or updated.
	TransactionsIngested int32 `db:"transactions_ingested" golem:"default=0"`
	// EntriesSkipped is how many bank lines or balances were ignored because they could not be read.
	EntriesSkipped int32 `db:"entries_skipped" golem:"default=0"`
	// ErrorCode is a short machine-readable reason the run failed or fell short; null when nothing went wrong.
	ErrorCode golem.Null[string] `db:"error_code" golem:"type=varchar(64)"`
	// PSUHeaders are the end-user request headers captured when the user started the run, replayed to the bank so it treats the sync as attended; null for unattended runs. Never exposed through the API.
	PSUHeaders golem.Null[string] `db:"psu_headers" golem:"internal;type=varchar(4096)"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for SyncRun.
func (SyncRun) GolemModel() golem.ModelSpec[SyncRun] {
	return golem.DefineModel(
		golem.Subscriptions[SyncRun](),
		golem.GraphQL[SyncRun](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own runs. A read-write credential may queue a run through RequestSync; runs are otherwise written only by the sync worker.
func (SyncRun) DefinePolicy(rules *golem.Rules[SyncRun], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := SyncRuns.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, RequestSync).CanCreate(own)
	}
}

package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type SyncTrigger string

const (
	TriggerManual     SyncTrigger = "manual"
	TriggerScheduled  SyncTrigger = "scheduled"
	TriggerConnection SyncTrigger = "connection"
)

func (SyncTrigger) GolemEnum() golem.EnumSpec[SyncTrigger] {
	return golem.DefineEnum(
		golem.EnumValue(TriggerManual, golem.GraphQLValue("manual")),
		golem.EnumValue(TriggerScheduled, golem.GraphQLValue("scheduled")),
		golem.EnumValue(TriggerConnection, golem.GraphQLValue("connection")),
	)
}

type SyncStatus string

const (
	SyncQueued    SyncStatus = "queued"
	SyncRunning   SyncStatus = "running"
	SyncSucceeded SyncStatus = "succeeded"
	SyncPartial   SyncStatus = "partial"
	SyncFailed    SyncStatus = "failed"
)

func (SyncStatus) GolemEnum() golem.EnumSpec[SyncStatus] {
	return golem.DefineEnum(
		golem.EnumValue(SyncQueued, golem.GraphQLValue("queued")),
		golem.EnumValue(SyncRunning, golem.GraphQLValue("running")),
		golem.EnumValue(SyncSucceeded, golem.GraphQLValue("succeeded")),
		golem.EnumValue(SyncPartial, golem.GraphQLValue("partial")),
		golem.EnumValue(SyncFailed, golem.GraphQLValue("failed")),
	)
}

type SyncRun struct {
	_ struct{} `golem:"model;id=nabu.SyncRun;table=sync_runs;graphql=SyncRun"`
	_ struct{} `golem:"index=idx_sync_runs_user_requested(user_id,requested_at)"`

	ID                   golem.UUID            `db:"id" golem:"id=nabu.SyncRun.ID;pk;default=uuid"`
	UserID               golem.UUID            `db:"user_id" golem:"internal;immutable"`
	JobID                string                `db:"job_id" golem:"unique;internal;immutable;type=varchar(64)"`
	Trigger              SyncTrigger           `db:"trigger" golem:"immutable"`
	Status               SyncStatus            `db:"status" golem:"default=queued"`
	RequestedAt          time.Time             `db:"requested_at" golem:"default=now;immutable"`
	StartedAt            golem.Null[time.Time] `db:"started_at"`
	FinishedAt           golem.Null[time.Time] `db:"finished_at"`
	AccountsSynced       int32                 `db:"accounts_synced" golem:"default=0"`
	AccountsFailed       int32                 `db:"accounts_failed" golem:"default=0"`
	TransactionsIngested int32                 `db:"transactions_ingested" golem:"default=0"`
	EntriesSkipped       int32                 `db:"entries_skipped" golem:"default=0"`
	ErrorCode            golem.Null[string]    `db:"error_code" golem:"type=varchar(64)"`
	PSUHeaders           golem.Null[string]    `db:"psu_headers" golem:"internal;type=varchar(4096)"`
}

func (SyncRun) GolemModel() golem.ModelSpec[SyncRun] {
	return golem.DefineModel(
		golem.Subscriptions[SyncRun](),
		golem.GraphQL[SyncRun](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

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

package store

import (
	"context"
	"errors"
	"sync"

	"github.com/eleven-am/golem/go/golem"
)

var errLedgerCorrectionChanged = errors.New("ledger corrections changed during regroup")

var ledgerRegroups sync.Map

// lockLedgerOf serialises full regroups per process on Nabu's single SQLite replica.
func lockLedgerOf(userID golem.UUID) func() {
	mutex, _ := ledgerRegroups.LoadOrStore(userID, &sync.Mutex{})
	lock := mutex.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

// LedgerRevision records the latest committed correction generation for one user.
type LedgerRevision struct {
	_ struct{} `golem:"model;id=nabu.LedgerRevision;table=ledger_revisions"`

	// ID is the user whose ledger changed.
	ID golem.UUID `db:"id" golem:"pk"`
	// Revision increases in the same transaction as the correction.
	Revision int64 `db:"revision"`
	// AppliedRevision is the newest correction generation fully regrouped.
	AppliedRevision int64 `db:"applied_revision" golem:"default=0"`
	// User owns the correction generation.
	User *User `db:"-" golem:"internal;relation=belongs_to;fields=id;references=id"`
}

// GolemModel keeps correction generations private and deletes them with the user.
func (LedgerRevision) GolemModel() golem.ModelSpec[LedgerRevision] {
	return golem.DefineModel(
		golem.RelationOptions(LedgerRevisions.User).OnDelete(golem.Cascade),
		golem.GraphQL[LedgerRevision](golem.GraphQLOperations()),
	)
}

// DefinePolicy leaves correction generations accessible to system transactions only.
func (LedgerRevision) DefinePolicy(*golem.Rules[LedgerRevision], Actor) {}

type ledgerRevisionReader interface {
	FindFirst(context.Context, ...golem.ReadOption[LedgerRevision]) (golem.Row[LedgerRevision], bool, error)
}

func readLedgerRevision(ctx context.Context, reader ledgerRevisionReader, userID golem.UUID) (LedgerRevision, error) {
	row, found, err := reader.FindFirst(ctx, LedgerRevisions.Where(LedgerRevisions.ID.Eq(userID)), LedgerRevisions.Select(LedgerRevisions.Revision, LedgerRevisions.AppliedRevision))
	if err != nil || !found {
		return LedgerRevision{}, err
	}
	fields := &rowFields[LedgerRevision]{row: row}
	value := LedgerRevision{Revision: required(fields, LedgerRevisions.Revision), AppliedRevision: required(fields, LedgerRevisions.AppliedRevision)}
	return value, fields.err
}

func advanceLedgerRevision(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (int64, error) {
	row, err := tx.LedgerRevisions.Upsert(ctx, LedgerRevisions.ByID.Value(userID),
		LedgerRevisions.Create(LedgerRevisions.ID.Create(userID), LedgerRevisions.Revision.Create(1)),
		LedgerRevisions.Update(LedgerRevisions.Revision.Increment(1)), LedgerRevisions.Select(LedgerRevisions.Revision))
	if err != nil {
		return 0, err
	}
	fields := &rowFields[LedgerRevision]{row: row}
	revision := required(fields, LedgerRevisions.Revision)
	return revision, fields.err
}

type regroupWriter struct {
	system    System[Principal]
	userID    golem.UUID
	plannedAt int64
	appliedAt int64
}

func newRegroupWriter(ctx context.Context, system System[Principal], userID golem.UUID) (regroupWriter, error) {
	revision, err := readLedgerRevision(ctx, system.LedgerRevisions, userID)
	return regroupWriter{system: system, userID: userID, plannedAt: revision.Revision, appliedAt: revision.AppliedRevision}, err
}

// transaction checks the generation after acquiring the database writer, so a
// correction and a batch of stale derived writes cannot pass the check together.
func (writer regroupWriter) transaction(ctx context.Context, work func(*SystemTx[Principal]) error) error {
	return writer.system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		revision, err := readLedgerRevision(ctx, tx.LedgerRevisions, writer.userID)
		if err != nil {
			return err
		}
		if writer.plannedAt != revision.Revision {
			return errLedgerCorrectionChanged
		}
		return work(tx)
	}, golem.RetryConflicts(syncConflictRetries))
}

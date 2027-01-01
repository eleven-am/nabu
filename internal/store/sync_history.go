package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
)

const (
	syncHistoryOperation     = "syncHistory"
	syncHistoryRevision      = "requested-desc-id-desc-quiet-folded-2"
	syncHistoryChunk         = 200
	syncRunRetention         = 90 * 24 * time.Hour
	syncHistoryMaxCandidates = uint32(syncRunRetention/config.MinSyncInterval) + listPageMaxCandidates
)

var finishedSyncStatuses = []SyncStatus{SyncSucceeded, SyncPartial, SyncFailed}

// SyncHistoryEntry is one line of the sync history: a run and how many runs it
// stands for. Consecutive scheduled runs that found nothing are folded into one
// entry covering From to To.
type SyncHistoryEntry struct {
	// Run is the detailed sync run for an entry representing one run.
	Run golem.Row[SyncRun] `golem:"graphql=run"`
	// Runs counts the sync runs represented by this entry.
	Runs int32 `golem:"graphql=runs"`
	// From is the beginning of the time span covered by the entry.
	From time.Time `golem:"graphql=from"`
	// To is the end of the time span covered by the entry.
	To time.Time `golem:"graphql=to"`
}

var syncRunsNewestFirst = rowKeyset[SyncRun, time.Time]{
	operation: syncHistoryOperation,
	leading:   SyncRuns.RequestedAt,
	id:        SyncRuns.ID,
	order:     SyncRuns.OrderBy(SyncRuns.RequestedAt.Desc(), SyncRuns.ID.Desc()),
	text:      timeText,
}

// SyncHistory returns one page of the caller's sync runs, newest first, folding
// consecutive scheduled runs that succeeded and found nothing into one entry. The
// cursor carries the position and an open fold, so a page ends and resumes
// without splitting one. It refuses with the invalid page cursor reason for a
// cursor it did not issue.
func SyncHistory(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[SyncHistoryArgs]) (golem.PageBatch[SyncHistoryEntry], error) {
	var failed golem.PageBatch[SyncHistoryEntry]
	resumed, err := syncHistoryCheckpointOf(request.State())
	if err != nil {
		return failed, err
	}
	page := syncHistoryPage{take: int(request.Take()), last: resumed.Position}
	if err := page.resume(ctx, caller, resumed.Fold); err != nil {
		return failed, err
	}
	budget := int(request.CandidateLimit())
	position := resumed.Position
	fetched := 0
	for fetched < budget {
		chunk := min(syncHistoryChunk, budget-fetched)
		rows, err := syncRunsAfter(ctx, caller, position, chunk)
		if err != nil {
			return failed, err
		}
		fetched += len(rows)
		for _, row := range rows {
			admitted, err := page.admit(row)
			if err != nil {
				return failed, err
			}
			if !admitted {
				return page.full(fetched)
			}
		}
		if len(rows) < chunk {
			return golem.PageItems(page.entries, uint32(fetched), nil), nil
		}
		if position, err = syncRunsNewestFirst.checkpointOf(rows[len(rows)-1]); err != nil {
			return failed, err
		}
	}
	return page.outOfBudget(fetched)
}

// syncHistoryCheckpoint is the page cursor of the sync history: where to continue
// and the fold still open at the end of the page.
type syncHistoryCheckpoint struct {
	Position []byte       `json:"position"`
	Fold     *carriedFold `json:"fold,omitempty"`
}

// carriedFold is a fold of quiet runs that did not fit in the page it started on.
type carriedFold struct {
	Run  golem.UUID `json:"run"`
	Runs int32      `json:"runs"`
	From time.Time  `json:"from"`
	To   time.Time  `json:"to"`
}

func syncHistoryCheckpointOf(state []byte) (syncHistoryCheckpoint, error) {
	var checkpoint syncHistoryCheckpoint
	if len(state) == 0 {
		return checkpoint, nil
	}
	if err := json.Unmarshal(state, &checkpoint); err != nil || len(checkpoint.Position) == 0 {
		return checkpoint, refuseInvalidPageCursor(syncHistoryOperation)(err)
	}
	return checkpoint, nil
}

func syncRunsAfter(ctx context.Context, caller *Caller[Principal], position []byte, take int) ([]golem.Row[SyncRun], error) {
	options := []golem.ReadOption[SyncRun]{
		SyncRuns.Where(golem.All[SyncRun]()),
		syncRunsNewestFirst.order,
		SyncRuns.Take(take),
		syncRunReturned(),
	}
	if len(position) > 0 {
		after, err := syncRunsNewestFirst.seekAfter(position)
		if err != nil {
			return nil, err
		}
		options = append(options, after)
	}
	return caller.SyncRuns.FindMany(ctx, options...)
}

// syncHistoryPage collects the entries of one history page and the positions
// needed to cut the page.
type syncHistoryPage struct {
	take        int
	entries     []SyncHistoryEntry
	lastIsQuiet bool
	last        []byte
	beforeLast  []byte
}

func (page *syncHistoryPage) resume(ctx context.Context, caller *Caller[Principal], fold *carriedFold) error {
	if fold == nil {
		return nil
	}
	run, found, err := caller.SyncRuns.FindFirst(ctx, SyncRuns.Where(SyncRuns.ID.Eq(fold.Run)), syncRunReturned())
	if err != nil || !found {
		return err
	}
	page.entries = []SyncHistoryEntry{{Run: run, Runs: fold.Runs, From: fold.From, To: fold.To}}
	page.lastIsQuiet = true
	return nil
}

// admit adds a run to the page, folding it into the last entry when both are
// quiet. It reports false when the page is full and the run does not belong.
func (page *syncHistoryPage) admit(row golem.Row[SyncRun]) (bool, error) {
	requestedAt, ok := golem.Value(row, SyncRuns.RequestedAt).Get()
	if !ok {
		return false, errIncompleteRow
	}
	quiet, err := foundNothingOnSchedule(row)
	if err != nil {
		return false, err
	}
	switch {
	case quiet && page.lastIsQuiet:
		folded := &page.entries[len(page.entries)-1]
		folded.Runs++
		folded.From = requestedAt
	case len(page.entries) == page.take:
		return false, nil
	default:
		page.beforeLast = page.last
		page.entries = append(page.entries, SyncHistoryEntry{Run: row, Runs: 1, From: requestedAt, To: requestedAt})
		page.lastIsQuiet = quiet
	}
	if page.last, err = syncRunsNewestFirst.checkpointOf(row); err != nil {
		return false, err
	}
	return true, nil
}

func (page *syncHistoryPage) full(fetched int) (golem.PageBatch[SyncHistoryEntry], error) {
	return page.batch(page.entries, fetched, syncHistoryCheckpoint{}, page.last)
}

func (page *syncHistoryPage) outOfBudget(fetched int) (golem.PageBatch[SyncHistoryEntry], error) {
	switch {
	case !page.lastIsQuiet:
		return page.full(fetched)
	case len(page.entries) > 1:
		return page.batch(page.entries[:len(page.entries)-1], fetched, syncHistoryCheckpoint{}, page.beforeLast)
	default:
		open := page.entries[0]
		newest, ok := golem.Value(open.Run, SyncRuns.ID).Get()
		if !ok {
			return golem.PageBatch[SyncHistoryEntry]{}, errIncompleteRow
		}
		carried := syncHistoryCheckpoint{Fold: &carriedFold{Run: newest, Runs: open.Runs, From: open.From, To: open.To}}
		return page.batch(nil, fetched, carried, page.last)
	}
}

func (page *syncHistoryPage) batch(entries []SyncHistoryEntry, fetched int, checkpoint syncHistoryCheckpoint, after []byte) (golem.PageBatch[SyncHistoryEntry], error) {
	checkpoint.Position = after
	next, err := json.Marshal(checkpoint)
	if err != nil {
		return golem.PageBatch[SyncHistoryEntry]{}, err
	}
	return golem.PageItems(entries, uint32(fetched), next), nil
}

// foundNothingOnSchedule reports whether the run was scheduled, succeeded and
// ingested nothing, failed no account, skipped no entry and recorded no error.
func foundNothingOnSchedule(row golem.Row[SyncRun]) (bool, error) {
	trigger, triggerOK := golem.Value(row, SyncRuns.Trigger).Get()
	status, statusOK := golem.Value(row, SyncRuns.Status).Get()
	ingested, ingestedOK := golem.Value(row, SyncRuns.TransactionsIngested).Get()
	failed, failedOK := golem.Value(row, SyncRuns.AccountsFailed).Get()
	skipped, skippedOK := golem.Value(row, SyncRuns.EntriesSkipped).Get()
	if !triggerOK || !statusOK || !ingestedOK || !failedOK || !skippedOK {
		return false, errIncompleteRow
	}
	_, hasErrorCode := golem.Value(row, SyncRuns.ErrorCode).Get()
	return trigger == TriggerScheduled && status == SyncSucceeded && ingested == 0 && failed == 0 && skipped == 0 && !hasErrorCode, nil
}

// WatchOwnSyncHistory selects the actor's sync runs, whose change invalidates the
// sync history.
func WatchOwnSyncHistory(_ context.Context, actor Actor, _ SyncHistoryArgs) (golem.Predicate[SyncRun], error) {
	return SyncRuns.UserID.Eq(actor.UserID), nil
}

// PurgeOldSyncRuns deletes finished sync runs older than 90 days for every user,
// always keeping each user's newest run. The system calls it on a schedule. A
// failure for one user is recorded and the others still run; the failures are
// returned joined.
func PurgeOldSyncRuns(ctx context.Context, system System[Principal], deps Dependencies) error {
	users, err := allUserIDs(ctx, system)
	if err != nil {
		return err
	}
	cutoff := deps.Now().Add(-syncRunRetention)
	var deleted int64
	var failures []error
	for _, userID := range users {
		purged, err := purgeOldSyncRunsOf(ctx, system, userID, cutoff)
		if err != nil {
			failures = append(failures, fmt.Errorf("purge old sync runs of user %s: %w", userID, err))
			continue
		}
		deleted += purged
	}
	deps.Log.InfoContext(ctx, "purged old sync runs", "deleted", deleted, "older_than", cutoff)
	return errors.Join(failures...)
}

func purgeOldSyncRunsOf(ctx context.Context, system System[Principal], userID golem.UUID, cutoff time.Time) (int64, error) {
	var deleted int64
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		latest, found, err := tx.SyncRuns.FindFirst(ctx,
			SyncRuns.Where(SyncRuns.UserID.Eq(userID)),
			syncRunsNewestFirst.order,
			SyncRuns.Select(SyncRuns.ID),
		)
		if err != nil || !found {
			return err
		}
		latestID, ok := golem.Value(latest, SyncRuns.ID).Get()
		if !ok {
			return errIncompleteRow
		}
		deleted, err = tx.SyncRuns.DeleteMany(ctx, SyncRuns.UserID.Eq(userID).And(SyncRuns.RequestedAt.LT(cutoff)).And(SyncRuns.Status.In(finishedSyncStatuses...)).And(SyncRuns.ID.Ne(latestID)))
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	return deleted, err
}

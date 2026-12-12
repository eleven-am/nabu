package store_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/store"
)

const regroupJobWait = 10 * time.Second

func (f ledgerFixture) awaitCorrection(t *testing.T, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(regroupJobWait)
	for time.Now().Before(deadline) {
		saved, err := f.env.System.Corrections.Count(context.Background(), store.Corrections.Where(store.Corrections.UserID.Eq(f.user.ID)))
		if err != nil {
			t.Fatalf("count corrections: %v", err)
		}
		if saved > 0 {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("the correction finished without saving: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("the correction was never saved")
}

func (f ledgerFixture) awaitEventSize(t *testing.T, recordID golem.UUID, size int) {
	t.Helper()
	deadline := time.Now().Add(regroupJobWait)
	for time.Now().Before(deadline) {
		if len(f.eventOf(t, recordID).records) == size {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the event of %s still has %d lines, want %d", recordID, len(f.eventOf(t, recordID).records), size)
}

func TestASavedCorrectionWhoseRegroupIsCancelledSucceedsAndIsRegroupedByTheWorker(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("A", "2026-12-01", "12.00", "DBIT", "Bakery", "CARTE 01/12/26 BAKERY"),
		ledgerLine("B", "2026-12-04", "12.00", "DBIT", "Boulangerie Paul", "CARTE 03/12/26 PAUL"),
	)
	fixture.regroup(t)
	first, second := fixture.recordID(t, fixture.current, "A"), fixture.recordID(t, fixture.current, "B")
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)

	unlock := store.LockLedgerOf(fixture.user.ID)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := store.Mutate(ctx, caller, store.MergeRecords, store.MergeRecordsArgs{RecordID: first, OtherRecordID: second})
		done <- err
	}()
	fixture.awaitCorrection(t, done)
	cancel()
	unlock()
	if err := <-done; err != nil {
		t.Fatalf("the merge was saved and its regroup queued, but it reported %v", err)
	}
	if stale := fixture.eventOf(t, first); len(stale.records) != 1 {
		t.Fatalf("event after the cancelled regroup = %+v, want the lines still apart", stale)
	}

	fixture.env.StartWorker(t)

	fixture.awaitEventSize(t, first, 2)
	if merged := fixture.eventOf(t, second); merged.groupedBy != store.GroupedByCorrection {
		t.Fatalf("merged event = %+v, want it grouped by your correction", merged)
	}
}

func TestRunningTheRegroupJobTwiceLeavesTheSameEvents(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	job := queue.Job[store.RegroupPayload]{Payload: store.RegroupPayload{UserID: fixture.user.ID.String()}}

	if err := store.RunRegroup(context.Background(), fixture.env.System, job); err != nil {
		t.Fatalf("first regroup job: %v", err)
	}
	once := fixture.events(t)
	if err := store.RunRegroup(context.Background(), fixture.env.System, job); err != nil {
		t.Fatalf("second regroup job: %v", err)
	}
	twice := fixture.events(t)

	if len(once) != 5 {
		t.Fatalf("first regroup job made %d events, want 5", len(once))
	}
	if !reflect.DeepEqual(once, twice) {
		t.Fatalf("second regroup job changed the events:\nonce  %+v\ntwice %+v", once, twice)
	}
	fixture.bankSends(t, fixture.current, ledgerLine("LATE", "2026-12-02", "9.00", "DBIT", "Kiosk", "CARTE 02/12/26 KIOSK"))
	if err := store.RunRegroup(context.Background(), fixture.env.System, job); err != nil {
		t.Fatalf("regroup job after new lines: %v", err)
	}
	if after := fixture.events(t); len(after) != 6 {
		t.Fatalf("regroup job after a new line made %d events, want 6", len(after))
	}
}

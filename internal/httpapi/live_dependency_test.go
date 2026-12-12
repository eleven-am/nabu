package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const liveQuietWindow = 500 * time.Millisecond

type liveLedger struct {
	t         *testing.T
	f         *fixture
	user      storetest.TestUser
	accountID golem.UUID
	booked    int
}

func newLiveLedger(t *testing.T, f *fixture, user storetest.TestUser) *liveLedger {
	t.Helper()
	return &liveLedger{t: t, f: f, user: user, accountID: createLiveAccount(t, f, user)}
}

func (l *liveLedger) newEvent() golem.UUID {
	l.t.Helper()
	face := l.book(nil)
	amount, _ := golem.NewDecimal(5000, 3)
	day, _ := golem.NewDate(2026, time.December, 1)
	created, err := l.f.env.System.Events.Create(context.Background(), store.Events.Create(
		store.Events.UserID.Create(l.user.ID), store.Events.Kind.Create(store.EventPurchase), store.Events.MoveKind.Create(store.MoveNone),
		store.Events.Date.Create(day), store.Events.Week.Create(day), store.Events.Month.Create(day),
		store.Events.Amount.Create(amount), store.Events.Currency.Create("EUR"), store.Events.Direction.Create(store.DirectionDebit),
		store.Events.AccountID.Create(l.accountID), store.Events.FaceRecordID.Create(face), store.Events.CounterLabel.Create(""),
		store.Events.PayeeKey.Create("shop"), store.Events.CategoryReason.Create(store.CategoryReasonNone),
		store.Events.GroupedBy.Create(store.GroupedByOtherMoneyOut), store.Events.Doubt.Create(store.DoubtNone),
		store.Events.Status.Create(store.RecordBooked), store.Events.Description.Create("event"),
		store.Events.Counted.Create(true), store.Events.Spend.Create(amount), store.Events.Received.Create(golem.Decimal{}),
	), store.Events.Select(store.Events.ID))
	require.NoError(l.t, err)
	id, _ := golem.Value(created, store.Events.ID).Get()
	return id
}

func (l *liveLedger) book(event *golem.UUID) golem.UUID {
	l.t.Helper()
	l.booked++
	reference := fmt.Sprintf("live-%d", l.booked)
	mapped, err := banking.MapRecord(enablebanking.TransactionEntry{
		EntryReference:       reference,
		Status:               "BOOK",
		BookingDate:          "2026-12-01",
		TransactionAmount:    enablebanking.Amount{Amount: "5.00", Currency: "EUR"},
		CreditDebitIndicator: "DBIT",
		Creditor:             &enablebanking.Party{Name: "Shop"},
	})
	require.NoError(l.t, err)
	ctx := context.Background()
	_, err = store.IngestRecords(ctx, l.f.env.System, l.user.ID, l.accountID, store.RecordFetch{Records: []banking.MappedRecord{mapped}, ObservedAt: l.f.env.Clock.Now()})
	require.NoError(l.t, err)
	row, found, err := l.f.env.System.Records.FindFirst(ctx,
		store.Records.Where(golem.And(store.Records.UserID.Eq(l.user.ID), store.Records.EntryReference.Eq(reference))), store.Records.Select(store.Records.ID))
	require.NoError(l.t, err)
	require.True(l.t, found, "record %s was not ingested", reference)
	id, _ := golem.Value(row, store.Records.ID).Get()
	if event != nil {
		l.move(id, *event)
	}
	return id
}

func (l *liveLedger) move(record, to golem.UUID) {
	l.t.Helper()
	_, err := l.f.env.System.Records.UpdateMany(context.Background(), store.Records.ID.In(record), store.Records.UpdateMany(store.Records.EventID.Set(to)))
	require.NoError(l.t, err)
}

func eventRecordsQuery(event golem.UUID) string {
	return fmt.Sprintf(`subscription { eventRecordsChanges(eventId: %q) }`, event.String())
}

func (live *liveSubscription) awaitPending(wait time.Duration) liveMessage {
	live.t.Helper()
	select {
	case read := <-live.pending:
		live.pending = nil
		require.NoError(live.t, read.err)
		return read.message
	case <-time.After(wait):
		live.t.Fatalf("no message within %s", wait)
		return liveMessage{}
	}
}

func (live *liveSubscription) requireOpenFor(window time.Duration) {
	live.t.Helper()
	if live.pending == nil {
		pending := make(chan liveRead, 1)
		live.pending = pending
		go func() {
			var message liveMessage
			err := live.conn.ReadJSON(&message)
			pending <- liveRead{message: message, err: err}
		}()
	}
	select {
	case read := <-live.pending:
		live.pending = nil
		live.t.Fatalf("the stream should have stayed open, got %q %s (err %v)", read.message.Type, read.message.Payload, read.err)
	case <-time.After(window):
	}
}

func TestAStreamOnOneEventStaysOpenWhenARecordIsBookedAndMovedBetweenOtherEvents(t *testing.T) {
	f := newFixture(t)
	user := syncableUser(t, f)
	ledger := newLiveLedger(t, f, user)
	eventA, eventB, eventC := ledger.newEvent(), ledger.newEvent(), ledger.newEvent()
	server := startLiveServer(t, f)
	pinnedToA := server.subscribe(t, user, eventRecordsQuery(eventA))
	watchingC := server.subscribe(t, user, eventRecordsQuery(eventC))

	record := ledger.book(&eventB)
	ledger.move(record, eventC)

	watchingC.requireInvalidated("the record arriving under event C")
	pinnedToA.requireOpenFor(liveQuietWindow)
	ledger.book(&eventA)
	pinnedToA.requireInvalidated("a later record booked under event A")
}

func TestAStreamOnOneEventResyncsWhenARecordMovesIntoIt(t *testing.T) {
	f := newFixture(t)
	user := syncableUser(t, f)
	ledger := newLiveLedger(t, f, user)
	eventA, eventB := ledger.newEvent(), ledger.newEvent()
	record := ledger.book(&eventB)
	server := startLiveServer(t, f)
	pinnedToA := server.subscribe(t, user, eventRecordsQuery(eventA))

	ledger.move(record, eventA)

	pinnedToA.requireInvalidated("a record moving from event B into event A")
}

func TestAStreamOnOneEventResyncsWhenARecordMovesOutOfIt(t *testing.T) {
	f := newFixture(t)
	user := syncableUser(t, f)
	ledger := newLiveLedger(t, f, user)
	eventA, eventC := ledger.newEvent(), ledger.newEvent()
	record := ledger.book(&eventA)
	server := startLiveServer(t, f)
	pinnedToA := server.subscribe(t, user, eventRecordsQuery(eventA))

	ledger.move(record, eventC)

	pinnedToA.requireInvalidated("a record moving from event A out to event C")
}

func TestAWriteCommittedWhilePublicationIsPausedStillInvalidatesTheOpenStreamOnceItResumes(t *testing.T) {
	f := newFixture(t)
	user := syncableUser(t, f)
	ledger := newLiveLedger(t, f, user)
	eventA := ledger.newEvent()
	server := newLiveServer(t, f)
	stream := server.subscribe(t, user, eventRecordsQuery(eventA))

	ledger.book(&eventA)
	stream.requireOpenFor(liveQuietWindow)
	server.runPublisher(t)

	stream.requireInvalidated("a record booked while publication was paused")
}

package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

var newYearsEveLateUTC = time.Date(2026, time.December, 31, 23, 30, 0, 0, time.UTC)

func paris(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	return zone
}

type seriesToday struct {
	standing store.RecurringStanding
	timing   store.RecurringTiming
}

func seriesTodayOf(t *testing.T, ctx context.Context, caller *store.Caller[store.Principal], seriesID golem.UUID) seriesToday {
	t.Helper()
	row, err := caller.RecurringSerieses.FindUnique(ctx, store.RecurringSerieses.ByID.Value(seriesID), store.RecurringSerieses.Select(store.RecurringSerieses.LastSeen, store.RecurringSerieses.Frequency))
	require.NoError(t, err)
	standing, err := store.RecurringSeries{}.Standing(ctx, row, store.RecurringSeriesFieldArgs{})
	require.NoError(t, err)
	timing, err := store.RecurringSeries{}.Timing(ctx, row, store.RecurringSeriesFieldArgs{})
	require.NoError(t, err)
	return seriesToday{standing: standing, timing: timing}
}

func newYearsEveBook(t *testing.T) recurringBook {
	t.Helper()
	env := storetest.New(t, storetest.WithClockStart(newYearsEveLateUTC))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("gym", "30.00", "2026-10-15", "2026-11-15", "2026-12-15")...)
	ledger.book(t, monthly("rent", "900.00", "2026-09-26", "2026-10-26", "2026-11-26")...)
	ledger.reconcile(t)
	return recurringBook{env: env, owner: alice}
}

func TestRecurringRowsUseTheViewersDayWhenItIsAlreadyNewYearInParis(t *testing.T) {
	book := newYearsEveBook(t)
	caller := book.env.Caller(t, book.owner, store.ScopeRead)
	ids := book.series(t, "gym", "rent")
	inParis := store.WithViewerZone(context.Background(), paris(t))

	assert.Equal(t, seriesToday{standing: store.RecurringStanding("due"), timing: store.RecurringTiming("upcoming")}, seriesTodayOf(t, inParis, caller, ids[0]))
	assert.Equal(t, store.RecurringStanding("late"), seriesTodayOf(t, inParis, caller, ids[1]).standing)
	assert.Equal(t, seriesToday{standing: store.RecurringStanding("due"), timing: store.RecurringTiming("paid")}, seriesTodayOf(t, context.Background(), caller, ids[0]))
	assert.Equal(t, store.RecurringStanding("due"), seriesTodayOf(t, context.Background(), caller, ids[1]).standing)
}

func TestRecurringViewGroupsByTheViewersMonthWhenItIsAlreadyJanuaryInParis(t *testing.T) {
	book := newYearsEveBook(t)
	view := func(ctx context.Context) shownRecurring {
		return shownRecurringOf(t, ctx, book.env, book.owner, store.RecurringViewArgs{Show: store.RecurringShowAll})
	}

	inParis := view(store.WithViewerZone(context.Background(), paris(t)))
	inUTC := view(context.Background())

	assert.Equal(t, "2027-01-01", inParis.Month.String())
	assert.Contains(t, groupIDs(inParis)[store.RecurringGroupToPay], book.series(t, "gym")[0])
	assert.Equal(t, "2026-12-01", inUTC.Month.String())
	assert.Contains(t, groupIDs(inUTC)[store.RecurringGroupPaid], book.series(t, "gym")[0])
}

func TestTheApplicationZoneDecidesTheDigestMondayAndItsDayLabels(t *testing.T) {
	mondayInParis := time.Date(2026, time.December, 6, 23, 30, 0, 0, time.UTC)
	world := reminderWorldOn(t, storetest.New(t, storetest.WithClockStart(mondayInParis), storetest.WithApplicationZone(paris(t))))
	namedPayee(t, world.env, world.ana, "anki", "Anki")
	namedPayee(t, world.env, world.ana, "bolt", "Bolt")
	world.addSeries(t, world.ana, "anki", "2026-11-07", store.RecurringActive)
	world.addSeries(t, world.ana, "bolt", "2026-11-08", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	assert.Contains(t, plainBody(message), "- Anki · Today · −€12.99\n- Bolt · Tomorrow · −€12.99\n")
}

func TestADeliveryBeforeTheApplicationZonesMondayDoesNotCountForTheDigestWeek(t *testing.T) {
	tuesdayInParis := time.Date(2026, time.December, 7, 23, 30, 0, 0, time.UTC)
	world := reminderWorldOn(t, storetest.New(t, storetest.WithClockStart(tuesdayInParis), storetest.WithApplicationZone(paris(t))))
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	world.addSeries(t, world.ana, "netflix", "2026-11-09", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	assert.Equal(t, "Netflix charges you this week.", message.Subject)
}

func TestPayeeSummaryStartsTheYearAndTheChartAtTheViewersDay(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(newYearsEveLateUTC))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	events := ledger.book(t, monthly("gym", "30.00", "2026-12-15")...)
	row, err := env.System.Events.FindUnique(context.Background(), store.Events.ByID.Value(events[0]), store.Events.Select(store.Events.PayeeKey))
	require.NoError(t, err)
	payeeKey, _ := golem.Value(row, store.Events.PayeeKey).Get()
	summary := func(ctx context.Context) store.PayeeSummaryResult {
		result, err := store.Query(ctx, env.Caller(t, alice, store.ScopeRead), store.PayeeSummary, store.PayeeSummaryArgs{PayeeKey: payeeKey})
		require.NoError(t, err)
		return result
	}

	inParis := summary(store.WithViewerZone(context.Background(), paris(t)))
	inUTC := summary(context.Background())

	require.Len(t, inParis.Currencies, 1)
	assert.Equal(t, "30", inParis.Currencies[0].Paid.String())
	assert.Equal(t, "0", inParis.Currencies[0].PaidThisYear.String())
	assert.Equal(t, "2027-01-01", inParis.ChartMonths[len(inParis.ChartMonths)-1].String())
	assert.Equal(t, "2026-02-01", inParis.ChartMonths[0].String())
	require.Len(t, inUTC.Currencies, 1)
	assert.Equal(t, "30", inUTC.Currencies[0].PaidThisYear.String())
	assert.Equal(t, "2026-12-01", inUTC.ChartMonths[len(inUTC.ChartMonths)-1].String())
	assert.Equal(t, &store.PayeeSpan{Count: 1, First: events15(t), Last: events15(t)}, inParis.Span)
}

func events15(t *testing.T) golem.Date {
	t.Helper()
	date, err := golem.ParseDate("2026-12-15")
	require.NoError(t, err)
	return date
}

func auckland(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("Pacific/Auckland")
	require.NoError(t, err)
	return zone
}

func trackedPayees(t *testing.T, caller *store.Caller[store.Principal]) []string {
	t.Helper()
	var payees []string
	for _, series := range recurringSeriesOf(t, caller) {
		payees = append(payees, series.payee)
	}
	return payees
}

func TestAMutationFromAViewerAlreadyInTomorrowSavesTheSameSeriesAsASync(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(newYearsEveLateUTC))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("gym", "30.00", "2026-08-22", "2026-09-22", "2026-10-22")...)
	ledger.book(t, monthly("rent", "900.00", "2026-10-26", "2026-11-26", "2026-12-26")...)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	afterSync := trackedPayees(t, caller)
	require.Contains(t, afterSync, "gym")
	inAuckland := store.WithViewerZone(context.Background(), auckland(t))

	_, err := store.Mutate(inAuckland, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesIDOf(t, env, alice, "rent")})
	require.NoError(t, err)

	assert.Equal(t, afterSync, trackedPayees(t, caller))
}

func seriesTimingOf(t *testing.T, ctx context.Context, caller *store.Caller[store.Principal], seriesID golem.UUID) store.RecurringTiming {
	t.Helper()
	row, err := caller.RecurringSerieses.FindUnique(ctx, store.RecurringSerieses.ByID.Value(seriesID), store.RecurringSerieses.Select(store.RecurringSerieses.LastSeen, store.RecurringSerieses.Frequency))
	require.NoError(t, err)
	timing, err := store.RecurringSeries{}.Timing(ctx, row, store.RecurringSeriesFieldArgs{})
	require.NoError(t, err)
	return timing
}

func TestARecurringRowPastItsExpectedDayIsOverdueOnlyOnceItsRegularIntervalHasPassed(t *testing.T) {
	book := newYearsEveBook(t)
	caller := book.env.Caller(t, book.owner, store.ScopeRead)
	rent := book.series(t, "rent")[0]

	assert.Equal(t, store.RecurringTimingAwaiting, seriesTimingOf(t, context.Background(), caller, rent))
	assert.Equal(t, store.RecurringTimingOverdue, seriesTimingOf(t, store.WithViewerZone(context.Background(), paris(t)), caller, rent))
}

package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type recurringBook struct {
	env   *storetest.Env
	owner storetest.TestUser
}

func newRecurringBook(t *testing.T) recurringBook {
	t.Helper()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.book(t, monthly("phone", "8.00", "2026-09-02", "2026-10-02", "2026-11-02", "2026-12-02")...)
	ledger.book(t, monthly("gym", "30.00", "2026-08-10", "2026-09-10", "2026-10-10")...)
	ledger.reconcile(t)
	return recurringBook{env: env, owner: alice}
}

type shownRecurring struct {
	store.RecurringViewResult
	entries []store.RecurringEntry
}

func shownRecurringOf(t *testing.T, ctx context.Context, env *storetest.Env, owner storetest.TestUser, args store.RecurringViewArgs) shownRecurring {
	t.Helper()
	caller := env.Caller(t, owner, store.ScopeRead)
	view, err := store.Query(ctx, caller, store.RecurringView, args)
	require.NoError(t, err)
	entries, err := store.EveryPage(ctx, caller, store.RecurringEntries, args)
	require.NoError(t, err)
	return shownRecurring{RecurringViewResult: view, entries: entries}
}

func (b recurringBook) view(t *testing.T, show store.RecurringShow, search string) shownRecurring {
	t.Helper()
	args := store.RecurringViewArgs{Show: show}
	if search != "" {
		args.Search = golem.InputValueOf(search)
	}
	return shownRecurringOf(t, context.Background(), b.env, b.owner, args)
}

func (b recurringBook) series(t *testing.T, payees ...string) []golem.UUID {
	t.Helper()
	ids := make([]golem.UUID, len(payees))
	for i, payee := range payees {
		ids[i] = seriesIDOf(t, b.env, b.owner, payee)
	}
	return ids
}

func groupIDs(view shownRecurring) map[store.RecurringGroupKind][]golem.UUID {
	groups := make(map[store.RecurringGroupKind][]golem.UUID, len(view.Groups))
	for _, entry := range view.entries {
		id, _ := golem.Value(entry.Series, store.RecurringSerieses.ID).Get()
		groups[entry.Group] = append(groups[entry.Group], id)
	}
	return groups
}

func summaryOf(view shownRecurring) map[store.RecurringTotalKind][]string {
	summary := make(map[store.RecurringTotalKind][]string, len(view.Summary))
	for _, line := range view.Summary {
		totals := []string{}
		for _, total := range line.Totals {
			totals = append(totals, total.Currency+" "+total.Amount.String())
		}
		summary[line.Kind] = totals
	}
	return summary
}

func TestRecurringViewDueThisMonthIncludesWhatIsAlreadyPaid(t *testing.T) {
	book := newRecurringBook(t)

	view := book.view(t, store.RecurringShowDue, "")

	assert.Equal(t, []store.RecurringGroupKind{store.RecurringGroupToPay, store.RecurringGroupPaid}, view.Groups)
	assert.Equal(t, book.series(t, "netflix"), groupIDs(view)[store.RecurringGroupToPay])
	assert.Equal(t, book.series(t, "phone"), groupIDs(view)[store.RecurringGroupPaid])
	assert.Equal(t, map[store.RecurringTotalKind][]string{
		store.RecurringTotalToPay: {"EUR 7"},
		store.RecurringTotalPaid:  {"EUR 8"},
		store.RecurringTotalMonth: {"EUR 15"},
	}, summaryOf(view))
	assert.Equal(t, "2026-12-01", view.Month.String())
}

func TestRecurringViewMaybeTotalsTheLateSeries(t *testing.T) {
	book := newRecurringBook(t)

	view := book.view(t, store.RecurringShowMaybe, "")

	assert.Equal(t, []store.RecurringGroupKind{store.RecurringGroupMaybe}, view.Groups)
	assert.Equal(t, book.series(t, "gym"), groupIDs(view)[store.RecurringGroupMaybe])
	assert.Equal(t, map[store.RecurringTotalKind][]string{store.RecurringTotalMaybe: {"EUR 30"}}, summaryOf(view))
}

func TestRecurringViewSummaryChangesWithTheFilter(t *testing.T) {
	book := newRecurringBook(t)

	assert.NotEqual(t, summaryOf(book.view(t, store.RecurringShowDue, "")), summaryOf(book.view(t, store.RecurringShowMaybe, "")))
	assert.Equal(t, summaryOf(book.view(t, store.RecurringShowDue, "")), summaryOf(book.view(t, store.RecurringShowAll, "")))
}

func TestRecurringViewSearchesSeriesByName(t *testing.T) {
	book := newRecurringBook(t)

	view := book.view(t, store.RecurringShowAll, "PHO")

	assert.True(t, view.Searching)
	assert.Equal(t, book.series(t, "phone"), groupIDs(view)[store.RecurringGroupMatches])
	assert.Equal(t, int32(1), view.Matched)
	assert.Equal(t, int32(3), view.Following)
}

func TestRecurringViewOfNothingIsEmpty(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	view, err := store.Query(context.Background(), env.Caller(t, alice, store.ScopeRead), store.RecurringView, store.RecurringViewArgs{Show: store.RecurringShowAll})

	require.NoError(t, err)
	assert.True(t, view.Empty)
}

func TestRecurringListNarrowsToOnePayee(t *testing.T) {
	book := newRecurringBook(t)

	rows, err := store.EveryPage(context.Background(), book.env.Caller(t, book.owner, store.ScopeRead), store.RecurringList, store.RecurringListArgs{PayeeKey: golem.InputValueOf("phone")})

	require.NoError(t, err)
	require.Len(t, rows, 1)
	id, _ := golem.Value(rows[0], store.RecurringSerieses.ID).Get()
	assert.Equal(t, book.series(t, "phone")[0], id)
}

func TestRecurringListAppliesTheSeriesAndThePayeeTogether(t *testing.T) {
	book := newRecurringBook(t)
	phone := book.series(t, "phone")[0]
	list := func(payee string) int {
		rows, err := store.EveryPage(context.Background(), book.env.Caller(t, book.owner, store.ScopeRead), store.RecurringList,
			store.RecurringListArgs{SeriesID: golem.InputValueOf(phone), PayeeKey: golem.InputValueOf(payee)})
		require.NoError(t, err)
		return len(rows)
	}

	assert.Equal(t, 1, list("phone"))
	assert.Equal(t, 0, list("netflix"))
}

func TestRecurringTotalsCoverEverySeriesWhileItsRowsScroll(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	amount, _ := golem.ParseDecimal("1.00")
	lastSeen, _ := golem.NewDate(2026, time.December, 1)
	for i := range 201 {
		_, err := env.System.RecurringSerieses.Create(context.Background(), store.RecurringSerieses.Create(
			store.RecurringSerieses.UserID.Create(alice.ID), store.RecurringSerieses.PayeeKey.Create(fmt.Sprintf("payee%03d", i)),
			store.RecurringSerieses.Currency.Create("EUR"), store.RecurringSerieses.Amount.Create(amount),
			store.RecurringSerieses.Frequency.Create(store.RecurringMonthly), store.RecurringSerieses.Origin.Create(store.RecurringDetected),
			store.RecurringSerieses.LastSeen.Create(lastSeen), store.RecurringSerieses.Occurrences.Create(3),
			store.RecurringSerieses.AnchorOn.Create(lastSeen), store.RecurringSerieses.AnchorAmount.Create(amount)))
		require.NoError(t, err)
	}

	view := shownRecurringOf(t, context.Background(), env, alice, store.RecurringViewArgs{Show: store.RecurringShowAll})

	assert.Equal(t, int32(201), view.Following)
	assert.Len(t, groupIDs(view)[store.RecurringGroupPaid], 201)
	assert.Equal(t, []string{"EUR 201"}, summaryOf(view)[store.RecurringTotalPaid])
}

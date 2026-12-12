package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
)

type tabFixture struct {
	ledgerFixture
}

func newTabFixture(t *testing.T) tabFixture {
	t.Helper()
	fixture := tabFixture{newLedgerFixture(t, "alice")}
	fixture.spendOn(t, fixture.current, "RH", "2026-11-28", "182.60", "RH Paris")
	fixture.spendOn(t, fixture.current, "UBER", "2026-11-29", "20.98", "Uber")
	fixture.spendOn(t, fixture.current, "TOWER", "2026-12-02", "102.70", "Tower of London")
	fixture.spendOn(t, fixture.current, "RENT", "2026-12-20", "900.00", "Landlord")
	fixture.regroup(t)
	return fixture
}

func (f tabFixture) writer(t *testing.T) *store.Caller[store.Principal] {
	t.Helper()
	return f.env.Caller(t, f.user, store.ScopeReadWrite)
}

func (f tabFixture) event(t *testing.T, entryReference string) golem.UUID {
	t.Helper()
	return f.eventOf(t, f.recordID(t, f.current, entryReference)).id
}

func (f tabFixture) createTab(t *testing.T, name string) store.TabView {
	t.Helper()
	tab, err := store.Mutate(context.Background(), f.writer(t), store.CreateTab, store.CreateTabArgs{Name: name})
	require.NoError(t, err)
	return tab
}

func (f tabFixture) add(t *testing.T, tabID golem.UUID, eventIDs ...golem.UUID) {
	t.Helper()
	_, err := store.Mutate(context.Background(), f.writer(t), store.AddToTab, store.TabEventsArgs{TabID: tabID, EventIDs: eventIDs})
	require.NoError(t, err)
}

func (f tabFixture) view(t *testing.T, caller *store.Caller[store.Principal], tabID golem.UUID) *store.TabView {
	t.Helper()
	tab, err := store.Query(context.Background(), caller, store.ViewTab, store.TabArgs{ID: tabID})
	require.NoError(t, err)
	return tab
}

func (f tabFixture) tabEvents(t *testing.T, tabID golem.UUID) []golem.UUID {
	t.Helper()
	rows, err := store.EveryPage(context.Background(), f.writer(t), store.TabTransactions, store.TabTransactionsArgs{TabID: tabID})
	require.NoError(t, err)
	return eventIDsOf(rows)
}

func eventIDsOf(rows []golem.Row[store.Event]) []golem.UUID {
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		ids[i], _ = golem.Value(row, store.Events.ID).Get()
	}
	return ids
}

func tabDate(t *testing.T, text string) golem.Date {
	t.Helper()
	date, err := golem.ParseDate(text)
	require.NoError(t, err)
	return date
}

func requireForbidden(t *testing.T, err error, action string) {
	t.Helper()
	var failure *golem.Error
	require.True(t, errors.As(err, &failure), "%s returned %v, want a golem error", action, err)
	assert.Equal(t, golem.CodeForbidden, failure.Code, "%s", action)
}

func TestTabIsCreatedRenamedAndDeleted(t *testing.T) {
	fixture := newTabFixture(t)
	ctx := context.Background()

	created, err := store.Mutate(ctx, fixture.writer(t), store.CreateTab, store.CreateTabArgs{
		Name: "  London & Paris  ", Note: golem.InputValueOf("Trip with my best friend"),
	})
	require.NoError(t, err)
	assert.Equal(t, "London & Paris", created.Name)
	require.NotNil(t, created.Note)
	assert.Equal(t, "Trip with my best friend", *created.Note)
	assert.Zero(t, created.Count)
	assert.Nil(t, created.First)
	assert.Empty(t, created.Totals)

	renamed, err := store.Mutate(ctx, fixture.writer(t), store.UpdateTab, store.UpdateTabArgs{
		ID: created.ID, Name: golem.InputValueOf("Paris"), Note: golem.NullInputValue[string](),
	})
	require.NoError(t, err)
	assert.Equal(t, "Paris", renamed.Name)
	assert.Nil(t, renamed.Note, "a null note clears it")

	listed, err := store.EveryPage(ctx, fixture.writer(t), store.ListTabs, store.TabsArgs{})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Paris", listed[0].Name)

	deleted, err := store.Mutate(ctx, fixture.writer(t), store.DeleteTab, store.DeleteTabArgs{ID: created.ID})
	require.NoError(t, err)
	assert.True(t, deleted)
	assert.Nil(t, fixture.view(t, fixture.writer(t), created.ID))
}

func TestTabNamesAndNotesAreValidated(t *testing.T) {
	fixture := newTabFixture(t)
	ctx := context.Background()

	for _, name := range []string{"   ", strings.Repeat("x", 81)} {
		_, err := store.Mutate(ctx, fixture.writer(t), store.CreateTab, store.CreateTabArgs{Name: name})
		assert.ErrorIs(t, err, golem.Reason("INVALID_TAB_NAME"), "a tab named %q", name)
	}
	_, err := store.Mutate(ctx, fixture.writer(t), store.CreateTab, store.CreateTabArgs{
		Name: "Trip", Note: golem.InputValueOf(strings.Repeat("n", 281)),
	})
	assert.ErrorIs(t, err, golem.Reason("INVALID_TAB_NOTE"), "a 281 character note")
	tab := fixture.createTab(t, "Trip")
	_, err = store.Mutate(ctx, fixture.writer(t), store.UpdateTab, store.UpdateTabArgs{ID: tab.ID, Name: golem.NullInputValue[string]()})
	assert.ErrorIs(t, err, golem.Reason("INVALID_VALUE"), "a null name")
}

func TestTransactionsAreAddedToAndRemovedFromATab(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "London & Paris")
	rh, uber := fixture.event(t, "RH"), fixture.event(t, "UBER")

	fixture.add(t, tab.ID, rh, uber)
	fixture.add(t, tab.ID, rh)

	assert.ElementsMatch(t, []golem.UUID{rh, uber}, fixture.tabEvents(t, tab.ID), "adding twice keeps one membership")
	assert.Equal(t, int32(2), fixture.view(t, fixture.writer(t), tab.ID).Count)

	_, err := store.Mutate(context.Background(), fixture.writer(t), store.RemoveFromTab, store.TabEventsArgs{TabID: tab.ID, EventIDs: []golem.UUID{rh}})
	require.NoError(t, err)

	assert.Equal(t, []golem.UUID{uber}, fixture.tabEvents(t, tab.ID))
	assert.Equal(t, int32(1), fixture.view(t, fixture.writer(t), tab.ID).Count)
}

func TestTabTotalsAreKeptPerCurrency(t *testing.T) {
	fixture := newTabFixture(t)
	pounds := fixture.addTypedAccount(t, "pounds", "GBP", "CACC")
	tube := ledgerLine("TFL", "2026-12-01", "10.50", "DBIT", "Transport for London", "TFL")
	tube.TransactionAmount.Currency = "GBP"
	fixture.bankSends(t, pounds, tube)
	fixture.bankSends(t, fixture.current, ledgerLine("PAYBACK", "2026-12-03", "50.00", "CRDT", "Best Friend", "Share of the hotel"))
	fixture.regroup(t)
	tab := fixture.createTab(t, "London & Paris")
	tubeEvent := fixture.eventOf(t, fixture.recordID(t, pounds, "TFL")).id

	fixture.add(t, tab.ID, fixture.event(t, "RH"), fixture.event(t, "UBER"), fixture.event(t, "PAYBACK"), tubeEvent)

	view := fixture.view(t, fixture.writer(t), tab.ID)
	require.NotNil(t, view)
	assert.Equal(t, int32(4), view.Count)
	require.NotNil(t, view.First)
	require.NotNil(t, view.Last)
	assert.Equal(t, "2026-11-28", view.First.String())
	assert.Equal(t, "2026-12-03", view.Last.String())
	totals := map[string][2]string{}
	for _, total := range view.Totals {
		totals[total.Currency] = [2]string{total.Spent.String(), total.Received.String()}
	}
	assert.Equal(t, map[string][2]string{"EUR": {"203.58", "50"}, "GBP": {"10.5", "0"}}, normalisedTotals(totals))
}

func normalisedTotals(totals map[string][2]string) map[string][2]string {
	trim := func(amount string) string {
		if !strings.Contains(amount, ".") {
			return amount
		}
		return strings.TrimSuffix(strings.TrimRight(amount, "0"), ".")
	}
	normalised := make(map[string][2]string, len(totals))
	for currency, pair := range totals {
		normalised[currency] = [2]string{trim(pair[0]), trim(pair[1])}
	}
	return normalised
}

func TestTabMembershipSurvivesALedgerRegroup(t *testing.T) {
	fixture := newTabFixture(t)
	rh, uber := fixture.recordID(t, fixture.current, "RH"), fixture.recordID(t, fixture.current, "UBER")
	correct(t, fixture.ledgerFixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: rh, OtherRecordID: uber})
	merged := fixture.eventOf(t, rh).id
	tab := fixture.createTab(t, "London & Paris")
	fixture.add(t, tab.ID, merged)

	correct(t, fixture.ledgerFixture, store.SplitRecord, store.RecordCorrectionArgs{RecordID: uber})

	halves := []golem.UUID{fixture.eventOf(t, rh).id, fixture.eventOf(t, uber).id}
	require.NotEqual(t, halves[0], halves[1], "the split made two events")
	require.True(t, halves[0] != merged || halves[1] != merged, "the regroup gave a half a new event id")
	assert.ElementsMatch(t, halves, fixture.tabEvents(t, tab.ID), "both bank lines stay in the tab")
	assert.Equal(t, int32(2), fixture.view(t, fixture.writer(t), tab.ID).Count)
}

func TestTabSuggestionsLeaveOutTheTabsTransactions(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "London & Paris")
	fixture.add(t, tab.ID, fixture.event(t, "RH"))

	rows, err := store.EveryPage(context.Background(), fixture.writer(t), store.TabSuggestions, store.TabSuggestionsArgs{
		TabID: tab.ID, From: tabDate(t, "2026-11-28"), To: tabDate(t, "2026-12-05"),
	})

	require.NoError(t, err)
	assert.ElementsMatch(t, []golem.UUID{fixture.event(t, "UBER"), fixture.event(t, "TOWER")}, eventIDsOf(rows))
}

func TestEventTabsNamesTheTabsHoldingAnEvent(t *testing.T) {
	fixture := newTabFixture(t)
	trip, flat := fixture.createTab(t, "London & Paris"), fixture.createTab(t, "Moving flat")
	tower := fixture.event(t, "TOWER")
	fixture.add(t, trip.ID, tower)
	fixture.add(t, flat.ID, fixture.event(t, "RENT"))

	holding, err := store.Query(context.Background(), fixture.writer(t), store.EventTabs, store.EventTabsArgs{EventID: tower})

	require.NoError(t, err)
	assert.Equal(t, []golem.UUID{trip.ID}, holding)
}

func TestAnotherUserCannotSeeOrChangeYourTabs(t *testing.T) {
	fixture := newTabFixture(t)
	ctx := context.Background()
	tab := fixture.createTab(t, "London & Paris")
	fixture.add(t, tab.ID, fixture.event(t, "RH"))
	mallory := fixture.env.Caller(t, fixture.env.AddUser(t, "mallory", store.RoleMember), store.ScopeReadWrite)

	assert.Nil(t, fixture.view(t, mallory, tab.ID))
	listed, err := store.EveryPage(ctx, mallory, store.ListTabs, store.TabsArgs{})
	require.NoError(t, err)
	assert.Empty(t, listed)
	seen, err := store.EveryPage(ctx, mallory, store.TabTransactions, store.TabTransactionsArgs{TabID: tab.ID})
	require.NoError(t, err)
	assert.Empty(t, seen)

	_, err = store.Mutate(ctx, mallory, store.UpdateTab, store.UpdateTabArgs{ID: tab.ID, Name: golem.InputValueOf("Mine")})
	require.Error(t, err, "renaming another user's tab")
	_, err = store.Mutate(ctx, mallory, store.DeleteTab, store.DeleteTabArgs{ID: tab.ID})
	require.Error(t, err, "deleting another user's tab")
	_, err = store.Mutate(ctx, mallory, store.RemoveFromTab, store.TabEventsArgs{TabID: tab.ID, EventIDs: []golem.UUID{fixture.event(t, "RH")}})
	require.Error(t, err, "emptying another user's tab")
	own, err := store.Mutate(ctx, mallory, store.CreateTab, store.CreateTabArgs{Name: "Mine"})
	require.NoError(t, err)
	_, err = store.Mutate(ctx, mallory, store.AddToTab, store.TabEventsArgs{TabID: own.ID, EventIDs: []golem.UUID{fixture.event(t, "UBER")}})
	assert.ErrorIs(t, err, golem.Reason("EVENT_NOT_FOUND"), "adding another user's transaction")

	assert.Equal(t, "London & Paris", fixture.view(t, fixture.writer(t), tab.ID).Name)
	assert.Len(t, fixture.tabEvents(t, tab.ID), 1)
}

func TestReadCredentialCannotChangeTabs(t *testing.T) {
	fixture := newTabFixture(t)
	ctx := context.Background()
	tab := fixture.createTab(t, "London & Paris")
	reader := fixture.env.Caller(t, fixture.user, store.ScopeRead)
	events := store.TabEventsArgs{TabID: tab.ID, EventIDs: []golem.UUID{fixture.event(t, "RH")}}

	_, err := store.Mutate(ctx, reader, store.CreateTab, store.CreateTabArgs{Name: "Another"})
	requireForbidden(t, err, "createTab")
	_, err = store.Mutate(ctx, reader, store.UpdateTab, store.UpdateTabArgs{ID: tab.ID, Name: golem.InputValueOf("Renamed")})
	requireForbidden(t, err, "updateTab")
	_, err = store.Mutate(ctx, reader, store.AddToTab, events)
	requireForbidden(t, err, "addToTab")
	_, err = store.Mutate(ctx, reader, store.RemoveFromTab, events)
	requireForbidden(t, err, "removeFromTab")
	_, err = store.Mutate(ctx, reader, store.DeleteTab, store.DeleteTabArgs{ID: tab.ID})
	requireForbidden(t, err, "deleteTab")

	assert.NotNil(t, fixture.view(t, reader, tab.ID), "a read credential still sees the tab")
}

func TestDeletingATabDeletesItsMembers(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "London & Paris")
	fixture.add(t, tab.ID, fixture.event(t, "RH"), fixture.event(t, "UBER"))

	_, err := store.Mutate(context.Background(), fixture.writer(t), store.DeleteTab, store.DeleteTabArgs{ID: tab.ID})
	require.NoError(t, err)

	members, err := fixture.env.System.TabMembers.Count(context.Background(), store.TabMembers.Where(store.TabMembers.TabID.Eq(tab.ID)))
	require.NoError(t, err)
	assert.Zero(t, members)
}

func TestTabListIsInvalidatedWhenATransactionIsAdded(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "London & Paris")
	publishEvents(t, fixture.env)
	stream, err := store.OpenTabListInvalidations(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead))
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	fixture.add(t, tab.ID, fixture.event(t, "RH"))

	require.True(t, invalidatedWithin(stream, invalidationDeadline), "tabs was not invalidated by addToTab")
}

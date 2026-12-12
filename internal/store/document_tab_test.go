package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
)

func TestATabStatementListsItsTransactionsInDateOrderWithTheDaysTheySpan(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "London & Paris")
	fixture.add(t, tab.ID, fixture.event(t, "TOWER"), fixture.event(t, "RH"))

	view, err := store.TabStatement(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), tab.ID)
	require.NoError(t, err)

	assert.Equal(t, "London & Paris", view.Tab.Name)
	assert.Equal(t, int32(2), view.Tab.Count)
	assert.Equal(t, int32(5), view.Tab.Days, "28 November to 2 December, both days counted")
	require.Len(t, view.Rows, 2)
	assert.Equal(t, fixture.event(t, "RH"), view.Rows[0].EventID)
	assert.Equal(t, fixture.event(t, "TOWER"), view.Rows[1].EventID)
	assert.Equal(t, []string{"Bank"}, view.Banks)
	require.Len(t, view.Tab.Totals, 1)
	assert.Equal(t, "285.3", decimalText(t, view.Tab.Totals[0].Spent))
}

func TestAnEmptyTabStatementSpansNoDays(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "Someday")

	view, err := store.TabStatement(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), tab.ID)
	require.NoError(t, err)

	assert.Zero(t, view.Tab.Days)
	assert.Empty(t, view.Rows)
	assert.Empty(t, view.Banks)
}

func TestATabStatementRefusesAnotherUsersTab(t *testing.T) {
	fixture := newTabFixture(t)
	tab := fixture.createTab(t, "Mine")
	bob := fixture.env.AddUser(t, "bob", store.RoleMember)

	_, err := store.TabStatement(context.Background(), fixture.env.Caller(t, bob, store.ScopeRead), tab.ID)

	assert.ErrorContains(t, err, "the tab does not exist")
	assert.True(t, store.RefusedAsUnknownDocumentSubject(err))
}

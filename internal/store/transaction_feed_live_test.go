package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type liveFeed struct {
	fixture ledgerFixture
	stream  golem.InvalidationStream
}

func newLiveFeed(t *testing.T, prepare func(*testing.T, ledgerFixture)) liveFeed {
	t.Helper()
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "BAKERY", "2026-11-01", "9.99", "Bakery")
	fixture.regroup(t)
	prepare(t, fixture)
	publishEvents(t, fixture.env)
	stream, err := store.OpenTransactionFeedInvalidations(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead))
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })
	return liveFeed{fixture: fixture, stream: stream}
}

func (live liveFeed) requireInvalidated(t *testing.T, change string) {
	t.Helper()
	require.True(t, invalidatedWithin(live.stream, invalidationDeadline), "transactionFeed was not invalidated by %s", change)
}

func TestTransactionFeedIsInvalidatedByANewBankLine(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	live.fixture.spendOn(t, live.fixture.current, "NEW", "2026-11-02", "3.00", "Newsagent")

	live.requireInvalidated(t, "a new bank line")
}

func TestTransactionFeedIsInvalidatedByARegroup(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		fixture.spendOn(t, fixture.current, "NEW", "2026-11-02", "3.00", "Newsagent")
	})

	live.fixture.regroup(t)

	live.requireInvalidated(t, "a regroup writing a new event")
}

func TestTransactionFeedIsInvalidatedByARecategorisation(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})
	food := live.fixture.categoryCalled(t, "Dining")

	_, err := store.Mutate(context.Background(), live.fixture.env.Caller(t, live.fixture.user, store.ScopeReadWrite), store.AssignCategory,
		store.AssignCategoryArgs{Scope: payeeScope("bakery"), CategoryID: golem.InputValueOf(food)})
	require.NoError(t, err)

	live.requireInvalidated(t, "a recategorisation")
}

func TestTransactionFeedIsInvalidatedByAPayeeMerge(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	_, err := live.fixture.env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(live.fixture.user.ID), store.PayeeRules.PayeeKey.Create("bakery"),
		store.PayeeRules.SameAs.Create("boulangerie"), store.PayeeRules.SameAsSource.Create(store.AliasWebsite)))
	require.NoError(t, err)

	live.requireInvalidated(t, "a payee merge")
}

func TestTransactionFeedIsInvalidatedByACategoryRename(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})
	category := live.fixture.categoryCalled(t, "Dining")

	_, err := live.fixture.env.System.Categories.Update(context.Background(), store.Categories.ByID.Value(category),
		store.Categories.Update(store.Categories.Name.Set("Food")), store.Categories.Select(store.Categories.ID))
	require.NoError(t, err)

	live.requireInvalidated(t, "a category rename")
}

func TestTransactionFeedIsInvalidatedByAPayeeRename(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		_, err := fixture.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
			store.PayeeIdentities.UserID.Create(fixture.user.ID), store.PayeeIdentities.PayeeKey.Create("bakery"),
			store.PayeeIdentities.DisplayName.Create("Bakery"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
			store.PayeeIdentities.Domain.Create("")))
		require.NoError(t, err)
	})

	_, err := live.fixture.env.System.PayeeIdentities.UpdateMany(context.Background(), store.PayeeIdentities.UserID.Eq(live.fixture.user.ID),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.DisplayName.Set("Boulangerie Paul")))
	require.NoError(t, err)

	live.requireInvalidated(t, "a payee rename")
}

func TestTransactionFeedIsInvalidatedByAnAccountRename(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	_, err := live.fixture.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(live.fixture.current.id),
		store.Accounts.Update(store.Accounts.Name.Set("Joint account")), store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)

	live.requireInvalidated(t, "an account rename")
}

func TestTransactionFeedStaysQuietWithoutChanges(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		newCategoryFixture(t, fixture.env, "bob").pay(t, payment{payee: "Bob shop", amount: "5.00"})
	})

	assert.False(t, invalidatedWithin(live.stream, quietPeriod), "transactionFeed was invalidated with no change after it opened")
}

func TestTransactionFeedIgnoresAnotherUsersChanges(t *testing.T) {
	var bob categoryFixture
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		bob = newCategoryFixture(t, fixture.env, "bob")
	})

	bob.pay(t, payment{payee: "Bob shop", amount: "5.00"})
	bob.regroup(t)
	_, err := live.fixture.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(bob.accountID),
		store.Accounts.Update(store.Accounts.Name.Set("Bob joint")), store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)
	storetest.AwaitPublishedEvents(t, live.fixture.env)

	assert.False(t, invalidatedWithin(live.stream, quietPeriod), "transactionFeed was invalidated by another user's changes")
}

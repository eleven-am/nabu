package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func opened(t *testing.T) func(golem.InvalidationStream, error) golem.InvalidationStream {
	return func(stream golem.InvalidationStream, err error) golem.InvalidationStream {
		t.Helper()
		require.NoError(t, err)
		t.Cleanup(func() { _ = stream.Close() })
		return stream
	}
}

func requireInvalidatedBy(t *testing.T, stream golem.InvalidationStream, change string) {
	t.Helper()
	require.True(t, invalidatedWithin(stream, invalidationDeadline), "not invalidated by %s", change)
}

func TestRecurringViewIsInvalidatedWhenASeriesIsHidden(t *testing.T) {
	book := newRecurringBook(t)
	publishEvents(t, book.env)
	stream := opened(t)(store.OpenRecurringViewInvalidations(context.Background(), book.env.Caller(t, book.owner, store.ScopeRead), store.RecurringShowDue))

	_, err := store.Mutate(context.Background(), book.env.Caller(t, book.owner, store.ScopeReadWrite), store.DismissRecurring, store.DismissRecurringArgs{SeriesID: book.series(t, "phone")[0]})
	require.NoError(t, err)

	requireInvalidatedBy(t, stream, "a hidden series")
}

func TestPayeeProfileIsInvalidatedByAMerge(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "20.00", "Anthropic Ireland")
	fixture.spendOn(t, fixture.current, "B", "2026-10-01", "20.00", "Anthropic")
	fixture.regroup(t)
	publishEvents(t, fixture.env)
	stream := opened(t)(store.OpenPayeeProfileInvalidations(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), "anthropic"))

	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropicireland", SameAs: "anthropic"})

	requireInvalidatedBy(t, stream, "a payee merge")
}

func TestOpenInvitesAreInvalidatedByARevocation(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	_, invite := identityInvite(t, env, admin)
	publishEvents(t, env)
	stream := opened(t)(store.OpenOpenInvitesInvalidations(context.Background(), env.Caller(t, admin, store.ScopeRead)))

	_, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.RevokeInvite, store.RevokeInviteArgs{ID: invite})
	require.NoError(t, err)

	requireInvalidatedBy(t, stream, "a revoked invite")
}

func TestActiveApiKeysAreInvalidatedByARevocation(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	key := identityCreateKey(t, env, owner, store.CreateApiKeyArgs{Name: "agent"})
	keyID, _ := golem.Value(key.ApiKey, store.ApiKeys.ID).Get()
	publishEvents(t, env)
	stream := opened(t)(store.OpenActiveApiKeysInvalidations(context.Background(), env.Caller(t, owner, store.ScopeRead)))

	_, err := store.Mutate(context.Background(), env.Caller(t, owner, store.ScopeReadWrite), store.RevokeApiKey, store.RevokeApiKeyArgs{ID: keyID})
	require.NoError(t, err)

	requireInvalidatedBy(t, stream, "a revoked key")
}

func TestActiveOAuthGrantsAdmitALiveReader(t *testing.T) {
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)

	opened(t)(store.OpenActiveOAuthGrantsInvalidations(context.Background(), env.Caller(t, owner, store.ScopeRead)))
}

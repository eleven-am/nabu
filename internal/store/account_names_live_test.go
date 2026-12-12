package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type namedLedgerRead struct {
	name string
	open func(context.Context, *store.Caller[store.Principal]) (golem.InvalidationStream, error)
}

type namedLedger struct {
	env    *storetest.Env
	owner  storetest.TestUser
	ledger *recurringLedger
	reads  []namedLedgerRead
}

func newNamedLedger(t *testing.T) namedLedger {
	t.Helper()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	events := ledger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	seriesID := seriesIDOf(t, env, alice, "gym")
	return namedLedger{env: env, owner: alice, ledger: ledger, reads: []namedLedgerRead{
		{"transactionFeed", store.OpenTransactionFeedInvalidations},
		{"eventsToCheck", store.OpenEventsToCheckInvalidations},
		{"eventRecords", func(ctx context.Context, caller *store.Caller[store.Principal]) (golem.InvalidationStream, error) {
			return store.OpenEventRecordsInvalidations(ctx, caller, events[0])
		}},
		{"recurringPayments", func(ctx context.Context, caller *store.Caller[store.Principal]) (golem.InvalidationStream, error) {
			return store.OpenRecurringPaymentsInvalidations(ctx, caller, seriesID)
		}},
	}}
}

func (n namedLedger) requireEveryReadInvalidatedBy(t *testing.T, change string, rename func(*testing.T)) {
	t.Helper()
	publishEvents(t, n.env)
	streams := make([]golem.InvalidationStream, len(n.reads))
	for i, read := range n.reads {
		streams[i] = opened(t)(read.open(context.Background(), n.env.Caller(t, n.owner, store.ScopeRead)))
	}

	rename(t)

	for i, read := range n.reads {
		require.True(t, invalidatedWithin(streams[i], invalidationDeadline), "%s not invalidated by %s", read.name, change)
	}
}

func (n namedLedger) sessionOfAccount(t *testing.T) golem.UUID {
	t.Helper()
	row, err := n.env.System.Accounts.FindUnique(context.Background(), store.Accounts.ByID.Value(n.ledger.account), store.Accounts.Select(store.Accounts.BankSessionID))
	require.NoError(t, err)
	sessionID, _ := golem.Value(row, store.Accounts.BankSessionID).Get()
	return sessionID
}

func TestReconnectingToARenamedBankRefreshesEveryLedgerReadThatShowsAccountNames(t *testing.T) {
	named := newNamedLedger(t)

	named.requireEveryReadInvalidatedBy(t, "a reconnection to a renamed bank", func(t *testing.T) {
		ctx := context.Background()
		session, err := named.env.System.BankSessions.Create(ctx, store.BankSessions.Create(
			store.BankSessions.UserID.Create(named.owner.ID), store.BankSessions.ExternalSessionID.Create("session-renamed"),
			store.BankSessions.AspspName.Create("BoursoBank"), store.BankSessions.AspspCountry.Create("FR"),
			store.BankSessions.ValidUntil.Create(named.env.Clock.Now().Add(90*24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
		require.NoError(t, err)
		sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
		_, err = named.env.System.Accounts.Update(ctx, store.Accounts.ByID.Value(named.ledger.account),
			store.Accounts.Update(store.Accounts.BankSessionID.Set(sessionID)))
		require.NoError(t, err)
	})
}

func TestASecondCurrencyAtTheSameBankRefreshesEveryLedgerReadThatShowsAccountNames(t *testing.T) {
	named := newNamedLedger(t)
	sessionID := named.sessionOfAccount(t)

	named.requireEveryReadInvalidatedBy(t, "a second currency at the bank", func(t *testing.T) {
		_, err := named.env.System.Accounts.Create(context.Background(), store.Accounts.Create(
			store.Accounts.UserID.Create(named.owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key-usd"),
			store.Accounts.ExternalID.Create("ext-usd"), store.Accounts.IBAN.Create("FR76usd"),
			store.Accounts.Name.Create("Dollars"), store.Accounts.Currency.Create("USD"), store.Accounts.AccountType.Create("CACC")),
			store.Accounts.Select(store.Accounts.ID))
		require.NoError(t, err)
	})
}

func TestAnAccountWithoutAKnownBankStillListsItsTransactions(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	ctx := context.Background()
	strayed := newRecurringLedger(t, env, bob)
	row, err := env.System.Accounts.FindUnique(ctx, store.Accounts.ByID.Value(strayed.account), store.Accounts.Select(store.Accounts.BankSessionID))
	require.NoError(t, err)
	bobsSession, _ := golem.Value(row, store.Accounts.BankSessionID).Get()
	account, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(alice.ID), store.Accounts.BankSessionID.Create(bobsSession), store.Accounts.AccountKey.Create("orphan"),
		store.Accounts.ExternalID.Create("ext-orphan"), store.Accounts.IBAN.Create("FR76orphan"),
		store.Accounts.Name.Create("Orphan"), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")),
		store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	events := (&recurringLedger{env: env, owner: alice, account: accountID}).book(t, monthly("shop", "5.00", "2026-11-01")...)
	names, err := store.LoadAccountDisplayNames(ctx, []golem.UUID{accountID}, store.AccountFieldArgs{})
	require.NoError(t, err)

	feed := everyPageOf(t, env, alice, `query Feed($event: UUID, $after: String) { transactionFeed(event: $event, after: $after) { items { accountName } next } }`,
		"transactionFeed", map[string]any{"event": events[0].String()})

	require.Len(t, feed, 1)
	var listed struct {
		AccountName string `json:"accountName"`
	}
	require.NoError(t, json.Unmarshal(feed[0], &listed))
	require.Equal(t, names[accountID], listed.AccountName)
}

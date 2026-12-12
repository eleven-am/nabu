package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func loadSeriesNames(t *testing.T, seriesIDs ...golem.UUID) map[golem.UUID]string {
	t.Helper()
	names, err := store.LoadRecurringSeriesNames(context.Background(), seriesIDs, store.RecurringSeriesFieldArgs{})
	if err != nil {
		t.Fatalf("load series names: %v", err)
	}
	return names
}

func TestSeriesNameIsTheBankNameOfItsLatestPayment(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("NETFLIX", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	seriesID := seriesIDOf(t, env, alice, "netflix")

	names := loadSeriesNames(t, seriesID)

	if names[seriesID] != "Netflix" {
		t.Fatalf("names = %v, want the cleaned bank name of the latest payment", names)
	}
}

func TestSeriesNameOfAVanishedSeriesIsEmptyButPresent(t *testing.T) {
	storetest.New(t)
	missing := golem.NewUUID([16]byte{9})

	names := loadSeriesNames(t, missing)

	if name, present := names[missing]; !present || name != "" {
		t.Fatalf("names = %v, want an empty entry for the missing series", names)
	}
}

func TestSeriesOfTwoUsersEachResolveTheirOwnName(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceLedger := newRecurringLedger(t, env, alice)
	bobLedger := newRecurringLedger(t, env, bob)
	aliceLedger.book(t, monthly("Netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	bobLedger.book(t, monthly("Netflix Intl", "7.00", "2026-09-06", "2026-10-06", "2026-11-06")...)
	aliceLedger.reconcile(t)
	bobLedger.reconcile(t)
	aliceSeries := seriesIDOf(t, env, alice, "netflix")
	bobSeries := seriesIDOf(t, env, bob, "netflixintl")

	names := loadSeriesNames(t, aliceSeries, bobSeries)

	if names[aliceSeries] != "Netflix" || names[bobSeries] != "Netflix Intl" {
		t.Fatalf("names = %v, want each user's own bank name", names)
	}
}

func TestSeriesNameReachesGraphQL(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("Netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)

	response := recurringGraphQL(t, env, alice, `{ recurringSeries { payeeKey name } }`)

	if !strings.Contains(response, `"payeeKey":"netflix","name":"Netflix"`) || strings.Contains(response, `"errors"`) {
		t.Fatalf("response = %s, want the series named Netflix", response)
	}
}

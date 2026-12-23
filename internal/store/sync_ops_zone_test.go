package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func parisAfterUTCMidnight(t *testing.T) (*time.Location, storetest.Option, storetest.Option) {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatalf("load Europe/Paris: %v", err)
	}
	return paris, storetest.WithApplicationZone(paris), storetest.WithClockStart(time.Date(2026, time.December, 4, 23, 30, 0, 0, time.UTC))
}

func TestAnUnattendedChargeAtHalfPastMidnightInParisCountsForTheParisDay(t *testing.T) {
	_, zone, clock := parisAfterUTCMidnight(t)
	env := newSyncEnv(t, zone, clock)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("p", 1), syncBalance("closingBooked", "1.00", "EUR"))
	if err := store.EnqueueDueSyncs(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	run := syncRunsOf(t, env, fixture.user)[0]

	if err := deliverSync(t, env, run); err != nil {
		t.Fatalf("scheduled delivery: %v", err)
	}

	row, err := env.System.BankSessions.FindUnique(context.Background(), store.BankSessions.ByID.Value(fixture.session),
		store.BankSessions.Select(store.BankSessions.UnattendedAccessDay))
	if err != nil {
		t.Fatalf("read the charged day: %v", err)
	}
	charged, _ := golem.Value(row, store.BankSessions.UnattendedAccessDay).Get()
	want, err := golem.NewDate(2026, time.December, 5)
	if err != nil {
		t.Fatalf("paris day: %v", err)
	}
	if charged != want {
		t.Fatalf("charged day = %v, want the Paris day %v", charged, want)
	}
}

func TestADailyLimitInParisIsAvailableAgainAtParisMidnight(t *testing.T) {
	paris, zone, clock := parisAfterUTCMidnight(t)
	env := newSyncEnv(t, zone, clock)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	bankRequires(env, "Bank", "Psu-Ip-Address")
	spendUnattendedBudget(t, env, fixture.session)

	availability := bankAvailabilityOf(t, env, fixture.user, fixture.session)

	parisMidnight := time.Date(2026, time.December, 6, 0, 0, 0, 0, paris)
	if availability.State != store.SyncDailyLimitReached || availability.AvailableAt == nil || !availability.AvailableAt.Equal(parisMidnight) {
		t.Fatalf("availability = %+v, want daily_limit_reached until %s", availability, parisMidnight)
	}
}

func TestABalanceSyncedAtHalfPastMidnightInParisIsDatedTheParisDay(t *testing.T) {
	_, zone, clock := parisAfterUTCMidnight(t)
	env := newSyncEnv(t, zone, clock)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	fixture.bankHolds(syncEntries("p", 1), syncBalance("closingBooked", "1.00", "EUR"))

	awaitSyncRun(t, env, fixture.requestRun(t).id)

	rows, err := env.System.Balances.FindMany(context.Background(),
		store.Balances.Where(store.Balances.AccountID.Eq(fixture.accounts[0].id)),
		store.Balances.Select(store.Balances.AsOf))
	if err != nil || len(rows) != 1 {
		t.Fatalf("balances = %d, error %v, want one", len(rows), err)
	}
	asOf, _ := golem.Value(rows[0], store.Balances.AsOf).Get()
	want, err := golem.NewDate(2026, time.December, 5)
	if err != nil {
		t.Fatalf("paris day: %v", err)
	}
	if asOf != want {
		t.Fatalf("balance as of %v, want the Paris day %v", asOf, want)
	}
}

package store_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/observe"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (l *recurringLedger) categorise(t *testing.T, eventID golem.UUID, name string) golem.UUID {
	t.Helper()
	ctx := context.Background()
	category, err := l.env.System.Categories.Create(ctx, store.Categories.Create(
		store.Categories.UserID.Create(l.owner.ID), store.Categories.Name.Create(name), store.Categories.Color.Create(store.ColorAsh)),
		store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create category %q: %v", name, err)
	}
	categoryID, _ := golem.Value(category, store.Categories.ID).Get()
	caller := l.env.Caller(t, l.owner, store.ScopeReadWrite)
	if _, err := store.Mutate(ctx, caller, store.AssignCategory, store.AssignCategoryArgs{
		Scope: store.CategoryScopeInput{EventID: golem.InputValueOf(eventID)}, CategoryID: golem.InputValueOf(categoryID)}); err != nil {
		t.Fatalf("categorise event: %v", err)
	}
	return categoryID
}

func loadSeriesCategories(t *testing.T, seriesIDs ...golem.UUID) map[golem.UUID]*store.CategoryRef {
	t.Helper()
	categories, err := store.LoadRecurringSeriesCategories(context.Background(), seriesIDs, store.RecurringSeriesFieldArgs{})
	if err != nil {
		t.Fatalf("load series categories: %v", err)
	}
	return categories
}

func categoryNameOf(t *testing.T, ref *store.CategoryRef) string {
	t.Helper()
	if ref == nil {
		t.Fatal("series has no category")
	}
	return ref.Name
}

func seriesIDOf(t *testing.T, env *storetest.Env, user storetest.TestUser, payee string) golem.UUID {
	t.Helper()
	for _, series := range recurringSeriesOf(t, env.Caller(t, user, store.ScopeRead)) {
		if series.payee == payee {
			return series.id
		}
	}
	t.Fatalf("no series for %s", payee)
	return golem.UUID{}
}

func TestSeriesCategoryIsTheEffectiveCategoryOfItsLatestCharge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	ledger.categorise(t, ids[0], "Old habit")
	ledger.categorise(t, ids[2], "Streaming")

	categories := loadSeriesCategories(t, seriesIDOf(t, env, alice, "netflix"))

	if categoryNameOf(t, categories[seriesIDOf(t, env, alice, "netflix")]) != "Streaming" {
		t.Fatalf("categories = %v, want Streaming from the latest charge", categories)
	}
}

func TestSeriesWhoseLatestChargeIsUncategorisedHasNoCategory(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("quillmore", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	ledger.categorise(t, ids[0], "Old habit")

	categories := loadSeriesCategories(t, seriesIDOf(t, env, alice, "quillmore"))

	seriesID := seriesIDOf(t, env, alice, "quillmore")
	if categories[seriesID] != nil {
		t.Fatalf("categories = %v, want none for an uncategorised latest charge", categories)
	}
}

func TestSeriesCategoryReachesGraphQLAsItsOwnCategoryOrNull(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ids := ledger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	ledger.reconcile(t)
	ledger.categorise(t, ids[2], "Streaming")

	response := recurringGraphQL(t, env, alice, `{ recurringSeries { payeeKey category { name } } }`)

	if !strings.Contains(response, `"payeeKey":"netflix","category":{"name":"Streaming"}`) || !strings.Contains(response, `"payeeKey":"gym","category":null`) || strings.Contains(response, `"errors"`) {
		t.Fatalf("response = %s, want netflix in Streaming and gym null", response)
	}
}

func TestSeriesCategoryReadsOnlyTheSeriesOwnersCharges(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	bobLedger := newRecurringLedger(t, env, bob)
	ids := bobLedger.book(t, monthly("gym", "30.00", "2026-09-10", "2026-10-10", "2026-11-10")...)
	bobLedger.reconcile(t)
	bobLedger.categorise(t, ids[2], "Fitness")
	bobSeries := seriesIDOf(t, env, bob, "gym")

	aliceLedger := newRecurringLedger(t, env, alice)
	aliceLedger.book(t, monthly("gym", "30.00", "2026-12-01")...)

	categories := loadSeriesCategories(t, bobSeries)

	if got := categoryNameOf(t, categories[bobSeries]); got != "Fitness" {
		t.Fatalf("category = %q, want Bob's Fitness, not influenced by Alice's later gym charge", got)
	}
}

func TestSeriesOfTwoUsersWithTheSameMerchantEachResolveTheirOwnCategory(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceLedger := newRecurringLedger(t, env, alice)
	bobLedger := newRecurringLedger(t, env, bob)
	aliceIDs := aliceLedger.book(t, monthly("netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	bobIDs := bobLedger.book(t, monthly("netflix", "7.00", "2026-09-06", "2026-10-06", "2026-11-06")...)
	aliceLedger.reconcile(t)
	bobLedger.reconcile(t)
	aliceLedger.categorise(t, aliceIDs[2], "Alice streaming")
	bobLedger.categorise(t, bobIDs[2], "Bob streaming")
	aliceSeries := seriesIDOf(t, env, alice, "netflix")
	bobSeries := seriesIDOf(t, env, bob, "netflix")

	categories := loadSeriesCategories(t, aliceSeries, bobSeries)

	if got := categoryNameOf(t, categories[aliceSeries]); got != "Alice streaming" {
		t.Fatalf("alice's series category = %q", got)
	}
	if got := categoryNameOf(t, categories[bobSeries]); got != "Bob streaming" {
		t.Fatalf("bob's series category = %q", got)
	}

	response := recurringGraphQL(t, env, alice, `{ recurringSeries { payeeKey category { name } } }`)
	if !strings.Contains(response, `"category":{"name":"Alice streaming"}`) || strings.Contains(response, "Bob streaming") {
		t.Fatalf("alice's response = %s, want only her own category", response)
	}
}

type readCounter struct {
	reads atomic.Int64
}

func (c *readCounter) ObserveGolem(_ context.Context, observation observe.Observation) {
	if observation.Kind() == observe.KindRead && observation.Phase() == observe.PhaseFinish {
		c.reads.Add(1)
	}
}

func (c *readCounter) readsDuring(load func()) int64 {
	before := c.reads.Load()
	load()
	return c.reads.Load() - before
}

func TestSeriesCategoriesForAWholeBatchAreReadTogether(t *testing.T) {
	counter := &readCounter{}
	env := storetest.New(t, storetest.WithObserver(counter))
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	const merchants = 100
	var charges []recurringEntry
	for n := range merchants {
		charges = append(charges, monthly(fmt.Sprintf("merchant%03d", n), "7.00", "2026-09-05", "2026-10-05", "2026-11-05")...)
	}
	eventIDs := ledger.book(t, charges...)
	ledger.reconcile(t)
	names := []string{"Watching", "Paying bills", "Training"}
	categoryIDs := make([]golem.UUID, len(names))
	for i, name := range names {
		category, err := env.System.Categories.Create(context.Background(), store.Categories.Create(
			store.Categories.UserID.Create(alice.ID), store.Categories.Name.Create(name), store.Categories.Color.Create(store.ColorAsh)),
			store.Categories.Select(store.Categories.ID))
		if err != nil {
			t.Fatalf("create category %q: %v", name, err)
		}
		categoryIDs[i], _ = golem.Value(category, store.Categories.ID).Get()
	}
	for n := range merchants {
		latest := eventIDs[3*n+2]
		if _, err := env.System.Events.UpdateMany(context.Background(), store.Events.ID.Eq(latest),
			store.Events.UpdateMany(store.Events.CategoryID.Set(categoryIDs[n%len(names)]))); err != nil {
			t.Fatalf("categorise merchant %d: %v", n, err)
		}
	}
	seriesIDs := make([]golem.UUID, merchants)
	for _, series := range recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead)) {
		var n int
		if _, err := fmt.Sscanf(series.payee, "merchant%03d", &n); err == nil {
			seriesIDs[n] = series.id
		}
	}

	var categories map[golem.UUID]*store.CategoryRef
	oneSeriesReads := counter.readsDuring(func() { loadSeriesCategories(t, seriesIDs[0]) })
	batchReads := counter.readsDuring(func() { categories = loadSeriesCategories(t, seriesIDs...) })

	if batchReads != oneSeriesReads {
		t.Errorf("loading %d series took %d reads, want the %d reads of one series", merchants, batchReads, oneSeriesReads)
	}
	for n, seriesID := range seriesIDs {
		if got := categoryNameOf(t, categories[seriesID]); got != names[n%len(names)] {
			t.Fatalf("merchant%03d category = %q, want %q", n, got, names[n%len(names)])
		}
	}
}

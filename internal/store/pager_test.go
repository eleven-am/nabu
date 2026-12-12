package store_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const scanPageSize = 3

type scanFixture struct {
	categoryFixture
	filter golem.Predicate[store.Record]
}

func newScanFixture(t *testing.T, rows int) scanFixture {
	t.Helper()
	env := storetest.New(t)
	fixture := newCategoryFixture(t, env, "alice")
	for i := range rows {
		fixture.spend(t, fmt.Sprintf("scan-%d", i), "shop")
	}
	filter := golem.And(store.Records.UserID.Eq(fixture.owner.ID), store.Records.GoneAt.IsNull())
	return scanFixture{categoryFixture: fixture, filter: filter}
}

func (f scanFixture) scan(t *testing.T, beforeNextPage func(previousPage []golem.UUID)) []golem.UUID {
	t.Helper()
	ids, err := store.ScanRecordIDs(context.Background(), f.env.System, scanPageSize, f.filter, beforeNextPage)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return ids
}

func (f scanFixture) allIDs(t *testing.T) []golem.UUID {
	t.Helper()
	return f.scan(t, func([]golem.UUID) {})
}

func TestPagedScanVisitsEveryRowOnceAcrossPages(t *testing.T) {
	f := newScanFixture(t, 7)

	ids := f.scan(t, func([]golem.UUID) {})

	if len(ids) != 7 || len(slices.Compact(slices.Clone(sortedIDs(ids)))) != 7 {
		t.Fatalf("scan visited %d rows, want 7 distinct", len(ids))
	}
}

func TestPagedScanKeepsTheNextRowWhenThePageTailStopsMatching(t *testing.T) {
	f := newScanFixture(t, 7)
	want := f.allIDs(t)

	got := f.scan(t, func(previousPage []golem.UUID) {
		tail := previousPage[len(previousPage)-1]
		if tail == want[scanPageSize-1] {
			_, err := f.env.System.Records.Update(context.Background(), store.Records.ByID.Value(tail),
				store.Records.Update(store.Records.GoneAt.Set(f.env.Clock.Now())))
			if err != nil {
				t.Fatalf("retire the tail: %v", err)
			}
		}
	})

	if !slices.Equal(got, want) {
		t.Fatalf("scan = %d rows, want all %d: the first row after the changed tail was dropped", len(got), len(want))
	}
}

func TestPagedScanContinuesWhenThePageTailIsDeleted(t *testing.T) {
	f := newScanFixture(t, 7)
	want := f.allIDs(t)
	deleted := want[scanPageSize-1]

	got := f.scan(t, func(previousPage []golem.UUID) {
		if previousPage[len(previousPage)-1] == deleted {
			if _, err := f.env.System.Records.Delete(context.Background(), store.Records.ByID.Value(deleted)); err != nil {
				t.Fatalf("delete tail: %v", err)
			}
		}
	})

	if !slices.Equal(got, want) {
		t.Fatalf("scan = %d rows, want the %d rows seen before and after the deleted tail", len(got), len(want))
	}
}

func sortedIDs(ids []golem.UUID) []golem.UUID {
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, func(a, b golem.UUID) int { return slices.Compare(a[:], b[:]) })
	return sorted
}

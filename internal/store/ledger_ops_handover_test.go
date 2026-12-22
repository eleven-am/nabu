package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func annotate(t *testing.T, fixture syncFixture, recordID golem.UUID) golem.UUID {
	t.Helper()
	ctx, system := context.Background(), fixture.env.System
	category, err := system.Categories.Create(ctx, store.Categories.Create(store.Categories.UserID.Create(fixture.user.ID), store.Categories.Name.Create("Coffee"),
		store.Categories.Color.Create(store.ColorAmber)), store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create a category: %v", err)
	}
	categoryID, _ := golem.Value(category, store.Categories.ID).Get()
	if _, err := system.Corrections.Create(ctx, store.Corrections.Create(store.Corrections.UserID.Create(fixture.user.ID), store.Corrections.RecordID.Create(recordID),
		store.Corrections.Kind.Create(store.CorrectionCategory), store.Corrections.CategoryID.Create(categoryID))); err != nil {
		t.Fatalf("set the category by hand: %v", err)
	}
	tab, err := system.Tabs.Create(ctx, store.Tabs.Create(store.Tabs.UserID.Create(fixture.user.ID), store.Tabs.Name.Create("Trip")), store.Tabs.Select(store.Tabs.ID))
	if err != nil {
		t.Fatalf("create a tab: %v", err)
	}
	tabID, _ := golem.Value(tab, store.Tabs.ID).Get()
	if _, err := system.TabMembers.Create(ctx, store.TabMembers.Create(store.TabMembers.UserID.Create(fixture.user.ID), store.TabMembers.TabID.Create(tabID), store.TabMembers.RecordID.Create(recordID))); err != nil {
		t.Fatalf("add the line to the tab: %v", err)
	}
	return tabID
}

func requireAnnotationsOn(t *testing.T, fixture syncFixture, tabID, recordID golem.UUID) {
	t.Helper()
	ctx, system := context.Background(), fixture.env.System
	corrections, err := system.Corrections.FindMany(ctx, store.Corrections.Where(store.Corrections.UserID.Eq(fixture.user.ID)), store.Corrections.Select(store.Corrections.RecordID))
	if err != nil || len(corrections) != 1 {
		t.Fatalf("corrections = %d (%v), want the hand-set category kept", len(corrections), err)
	}
	if on, _ := golem.Value(corrections[0], store.Corrections.RecordID).Get(); on != recordID {
		t.Fatalf("category correction on %s, want the booked line %s", on, recordID)
	}
	members, err := system.TabMembers.FindMany(ctx, store.TabMembers.Where(store.TabMembers.TabID.Eq(tabID)), store.TabMembers.Select(store.TabMembers.RecordID))
	if err != nil || len(members) != 1 {
		t.Fatalf("tab members = %d (%v), want one", len(members), err)
	}
	if on, _ := golem.Value(members[0], store.TabMembers.RecordID).Get(); on != recordID {
		t.Fatalf("tab holds %s, want the booked line %s", on, recordID)
	}
}

func TestIngestRecordsCarriesWhatWasAttachedToAPendingLineBookedUnderANewID(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE COFFEE")))
	tabID := annotate(t, fixture, recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-P").id)

	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-B", "", "BOOK", "CARTE COFFEE")))

	booked := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-B")
	requireAnnotationsOn(t, fixture, tabID, booked.id)
}

func TestIngestRecordsCarriesWhatWasAttachedWhenTheBookedLineArrivesAfterThePendingOneVanished(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE COFFEE")))
	tabID := annotate(t, fixture, recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-P").id)
	ingestRecords(t, fixture, nil)

	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-B", "", "BOOK", "CARTE COFFEE")))

	booked := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-B")
	requireAnnotationsOn(t, fixture, tabID, booked.id)
}

func TestIngestRecordsCarriesWhatWasAttachedToALineBookedOnTheLastDayOfTheTwinWindow(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("ER-P", "", "PDNG", "CARTE COFFEE")))
	tabID := annotate(t, fixture, recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-P").id)
	ingestRecords(t, fixture, nil)
	late := bankLine("ER-B", "", "BOOK", "CARTE COFFEE")
	late.BookingDate = "2026-12-06"

	ingestRecords(t, fixture, fetchedRecords(t, late))

	booked := recordWithKey(t, storedRecords(t, fixture, fixture.accounts[0]), "ref:ER-B")
	requireAnnotationsOn(t, fixture, tabID, booked.id)
}

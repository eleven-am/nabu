package store_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
)

func TestIngestRecordsUpdatesABookedLineWithoutAnIDWhenTheBankRewordsIt(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE")))
	before := storedRecords(t, fixture, fixture.accounts[0])

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE PARIS")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	if result != (store.RecordIngest{Updated: 1}) || len(records) != 1 || records[0].id != before[0].id || records[0].remittance != "CARTE COFFEE PARIS" {
		t.Fatalf("ingest = %+v, records = %+v, want the stored line reworded", result, records)
	}
}

func TestIngestRecordsInsertsARewordedLineWhenItCouldBeEitherOfTwoStoredOnes(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE"), bankLine("", "", "BOOK", "CARTE TEA")))

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE JUICE")))

	if records := storedRecords(t, fixture, fixture.accounts[0]); result != (store.RecordIngest{Inserted: 1}) || len(records) != 3 {
		t.Fatalf("ingest = %+v, records = %+v, want the line kept apart", result, records)
	}
}

func TestIngestRecordsInsertsANewLineBesideAReturnedOneWithTheSameDatesAndAmount(t *testing.T) {
	env := newSyncEnv(t)
	fixture := newSyncFixture(t, env, "alice", "acc-1")
	ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE")))
	before := storedRecords(t, fixture, fixture.accounts[0])

	result := ingestRecords(t, fixture, fetchedRecords(t, bankLine("", "", "BOOK", "CARTE COFFEE"), bankLine("", "", "BOOK", "CARTE TEA")))

	records := storedRecords(t, fixture, fixture.accounts[0])
	kept := slices.IndexFunc(records, func(record storedRecord) bool { return record.id == before[0].id })
	if result != (store.RecordIngest{Inserted: 1}) || len(records) != 2 || kept == -1 || records[kept].remittance != "CARTE COFFEE" {
		t.Fatalf("ingest = %+v, records = %+v, want the new line stored beside the returned one", result, records)
	}
}

package store

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

func mustOfferDate(t *testing.T, value string) golem.Date {
	t.Helper()
	date, err := golem.ParseDate(value)
	if err != nil {
		t.Fatalf("parse %s: %v", value, err)
	}
	return date
}

func TestTrackingBesideUsesTheMostRecentlySeenShownSeries(t *testing.T) {
	record := func(id byte, frequency recurring.Frequency, lastSeen string, status RecurringStatus) seriesRecord {
		return seriesRecord{id: golem.UUID{id}, frequency: frequency, lastSeen: mustOfferDate(t, lastSeen), status: status}
	}
	records := []seriesRecord{
		record(1, recurring.Monthly, "2026-10-01", RecurringActive),
		record(2, recurring.Quarterly, "2026-12-05", RecurringDismissed),
		record(3, recurring.Monthly, "2026-01-05", RecurringActive),
		record(4, recurring.Yearly, "2026-12-01", RecurringActive),
	}

	chosen, found := latestShownSeries(records, mustOfferDate(t, "2026-12-08"))

	if !found || chosen.id != (golem.UUID{4}) || chosen.frequency != recurring.Yearly {
		t.Fatalf("chosen = %+v found %t, want the yearly series last seen on 2026-12-01", chosen, found)
	}
}

func TestTrackingBesideBreaksADayTieOnTheSeriesID(t *testing.T) {
	records := []seriesRecord{
		{id: golem.UUID{9}, frequency: recurring.Monthly, lastSeen: mustOfferDate(t, "2026-12-01"), status: RecurringActive},
		{id: golem.UUID{2}, frequency: recurring.Quarterly, lastSeen: mustOfferDate(t, "2026-12-01"), status: RecurringActive},
	}

	chosen, _ := latestShownSeries(records, mustOfferDate(t, "2026-12-08"))

	if chosen.id != (golem.UUID{2}) {
		t.Fatalf("chosen = %v, want the lower id on a tie", chosen.id)
	}
}

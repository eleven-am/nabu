package store_test

import (
	"maps"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func TestAPossibleDuplicateCountsOnceUntilItIsDecided(t *testing.T) {
	cases := []struct {
		name   string
		decide func(t *testing.T, f ledgerFixture, card, accountCopy golem.UUID)
		spent  string
	}{
		{"unresolved", func(*testing.T, ledgerFixture, golem.UUID, golem.UUID) {}, "15.80"},
		{"kept separate", func(t *testing.T, f ledgerFixture, _, accountCopy golem.UUID) {
			correct(t, f, store.SplitRecord, store.RecordCorrectionArgs{RecordID: accountCopy})
		}, "31.60"},
		{"merged", func(t *testing.T, f ledgerFixture, card, accountCopy golem.UUID) {
			correct(t, f, store.MergeRecords, store.MergeRecordsArgs{RecordID: accountCopy, OtherRecordID: card})
		}, "15.80"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fixture := newLedgerFixture(t, "alice")
			cardLine := ledgerLine("CARD", "2026-11-06", "15.80", "DBIT", "TY VORN", "CARTE 05/11/26 TY VORN")
			cardLine.TransactionDate = "2026-11-05"
			fixture.bankSends(t, fixture.card, cardLine)
			fixture.bankSends(t, fixture.current, ledgerLine("COPY", "2026-11-07", "15.80", "DBIT", "LE BISTROT", "CARTE 05/11/26 LE BISTROT CB*9012"))
			fixture.regroup(t)

			c.decide(t, fixture, fixture.recordID(t, fixture.card, "CARD"), fixture.recordID(t, fixture.current, "COPY"))
			fixture.regroup(t)

			totals := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11)
			want := insightsDecimal(t, c.spent)
			if totals.spent != want {
				t.Errorf("month spent = %s, want %s", totals.spent, want)
			}
			if !maps.Equal(totals.categories, map[string]string{"-": want}) {
				t.Errorf("category totals = %v, want %s uncategorised", totals.categories, want)
			}
		})
	}
}

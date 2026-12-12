package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func (f ledgerFixture) eventsToCheck(t *testing.T) map[golem.UUID]store.EventDoubt {
	t.Helper()
	rows, err := store.EveryPage(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), store.EventsToCheck, store.EventsToCheckArgs{})
	if err != nil {
		t.Fatalf("events to check: %v", err)
	}
	doubts := map[golem.UUID]store.EventDoubt{}
	for _, row := range rows {
		face, _ := golem.Value(row, store.Events.FaceRecordID).Get()
		doubts[face], _ = golem.Value(row, store.Events.Doubt).Get()
	}
	return doubts
}

func TestEveryKindOfDoubtNeedsALook(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	cardLine := ledgerLine("CARD", "2026-11-06", "15.80", "DBIT", "TY VORN", "CARTE 05/11/26 TY VORN")
	cardLine.TransactionDate = "2026-11-05"
	fixture.bankSends(t, fixture.card, cardLine, ledgerLine("BILL", "2026-11-24", "1221.67", "CRDT", "", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI"))
	fixture.bankSends(t, fixture.current,
		ledgerLine("COPY", "2026-11-07", "15.80", "DBIT", "LE BISTROT", "CARTE 05/11/26 LE BISTROT CB*9012"),
		ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"),
		ledgerLine("TR", "2026-11-20", "500.00", "DBIT", "Trade Republic", "VIR SEPA Trade Republic"),
		ledgerLine("SHOP", "2026-11-21", "9.00", "DBIT", "Monoprix", "CARTE 21/11/26 MONOPRIX"),
	)
	fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.regroup(t)
	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: fixture.recordID(t, fixture.current, "TR")})

	doubts := fixture.eventsToCheck(t)

	want := map[golem.UUID]store.EventDoubt{
		fixture.recordID(t, fixture.current, "COPY"): store.DoubtPossibleDuplicate,
		fixture.recordID(t, fixture.current, "WIRE"): store.DoubtPossibleMove,
		fixture.recordID(t, fixture.savings, "BACK"): store.DoubtPossibleMove,
		fixture.recordID(t, fixture.current, "TR"):   store.DoubtOtherSideUnknown,
		fixture.recordID(t, fixture.card, "BILL"):    store.DoubtBillOrRefund,
		fixture.recordID(t, fixture.card, "CARD"):    store.DoubtPossibleDuplicate,
	}
	for face, doubt := range want {
		if doubts[face] != doubt {
			t.Errorf("event of %s needs a look for %q, want %q", face, doubts[face], doubt)
		}
	}
	if shop := fixture.recordID(t, fixture.current, "SHOP"); doubts[shop] != "" {
		t.Errorf("a plain purchase is listed as %q, want it left out", doubts[shop])
	}
}

func TestDecidingADoubtTakesTheEventOffTheList(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.regroup(t)
	wire := fixture.recordID(t, fixture.current, "WIRE")
	if fixture.eventsToCheck(t)[wire] != store.DoubtPossibleMove {
		t.Fatal("the mirror pair is not listed as a possible move")
	}

	correct(t, fixture, store.MarkNotMove, store.RecordCorrectionArgs{RecordID: wire})
	correct(t, fixture, store.MarkNotMove, store.RecordCorrectionArgs{RecordID: fixture.recordID(t, fixture.savings, "BACK")})

	if doubts := fixture.eventsToCheck(t); len(doubts) != 0 {
		t.Fatalf("after deciding, %d events still need a look: %v", len(doubts), doubts)
	}
}

func TestEventsToCheckBelongToTheCaller(t *testing.T) {
	alice := newLedgerFixture(t, "alice")
	alice.bankSends(t, alice.current, ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	alice.bankSends(t, alice.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	alice.regroup(t)
	bob := alice.env.AddUser(t, "bob", store.RoleMember)

	rows, err := store.EveryPage(context.Background(), alice.env.Caller(t, bob, store.ScopeRead), store.EventsToCheck, store.EventsToCheckArgs{})
	if err != nil || len(rows) != 0 {
		t.Fatalf("bob sees %d of alice's events, error %v", len(rows), err)
	}
	if doubts := alice.eventsToCheck(t); len(doubts) != 2 {
		t.Fatalf("alice sees %d events to check, want her two", len(doubts))
	}
}

func TestEachDoubtIsClearedByTheMatchingCorrection(t *testing.T) {
	possibleMove := func(t *testing.T) ledgerFixture {
		fixture := newLedgerFixture(t, "alice")
		fixture.bankSends(t, fixture.current, ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"))
		fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
		return fixture
	}
	cardCopy := func(t *testing.T) ledgerFixture {
		fixture := newLedgerFixture(t, "alice")
		cardLine := ledgerLine("CARD", "2026-11-06", "15.80", "DBIT", "TY VORN", "CARTE 05/11/26 TY VORN")
		cardLine.TransactionDate = "2026-11-05"
		fixture.bankSends(t, fixture.card, cardLine)
		fixture.bankSends(t, fixture.current, ledgerLine("COPY", "2026-11-07", "15.80", "DBIT", "LE BISTROT", "CARTE 05/11/26 LE BISTROT CB*9012"))
		return fixture
	}
	oneSided := func(t *testing.T) ledgerFixture {
		fixture := newLedgerFixture(t, "alice")
		fixture.bankSends(t, fixture.current, ledgerLine("TR", "2026-11-20", "500.00", "DBIT", "Trade Republic", "VIR SEPA Trade Republic"))
		fixture.regroup(t)
		correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: fixture.recordID(t, fixture.current, "TR")})
		return fixture
	}
	cardCredit := func(t *testing.T) ledgerFixture {
		fixture := newLedgerFixture(t, "alice")
		fixture.bankSends(t, fixture.card, ledgerLine("BILL", "2026-11-24", "1221.67", "CRDT", "", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI"))
		return fixture
	}
	cases := []struct {
		name    string
		prepare func(*testing.T) ledgerFixture
		account func(ledgerFixture) syncAccount
		line    string
		doubt   store.EventDoubt
		decide  func(*testing.T, ledgerFixture, golem.UUID)
		cleared []string
	}{
		{"a possible move said not to be one", possibleMove, func(f ledgerFixture) syncAccount { return f.current }, "WIRE", store.DoubtPossibleMove,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkNotMove, store.RecordCorrectionArgs{RecordID: record})
			}, []string{"WIRE", "BACK"}},
		{"a possible move said to be one", possibleMove, func(f ledgerFixture) syncAccount { return f.current }, "WIRE", store.DoubtPossibleMove,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkMove, store.MarkMoveArgs{RecordID: record})
			}, []string{"WIRE", "BACK"}},
		{"a possible duplicate kept separate", cardCopy, func(f ledgerFixture) syncAccount { return f.current }, "COPY", store.DoubtPossibleDuplicate,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.SplitRecord, store.RecordCorrectionArgs{RecordID: record})
			}, []string{"COPY", "CARD"}},
		{"a possible duplicate merged", cardCopy, func(f ledgerFixture) syncAccount { return f.current }, "COPY", store.DoubtPossibleDuplicate,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MergeRecords, store.MergeRecordsArgs{RecordID: record, OtherRecordID: f.recordID(t, f.card, "CARD")})
			}, []string{"COPY", "CARD"}},
		{"a move whose other account is picked", oneSided, func(f ledgerFixture) syncAccount { return f.current }, "TR", store.DoubtOtherSideUnknown,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkMove, store.MarkMoveArgs{RecordID: record, AccountID: golem.InputValueOf(f.savings.id)})
			}, []string{"TR"}},
		{"a card credit said to be income", cardCredit, func(f ledgerFixture) syncAccount { return f.card }, "BILL", store.DoubtBillOrRefund,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkIncome, store.RecordCorrectionArgs{RecordID: record})
			}, []string{"BILL"}},
		{"a card credit said to be a refund", cardCredit, func(f ledgerFixture) syncAccount { return f.card }, "BILL", store.DoubtBillOrRefund,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkRefund, store.RecordCorrectionArgs{RecordID: record})
			}, []string{"BILL"}},
		{"a card credit said to be a card bill", cardCredit, func(f ledgerFixture) syncAccount { return f.card }, "BILL", store.DoubtBillOrRefund,
			func(t *testing.T, f ledgerFixture, record golem.UUID) {
				correct(t, f, store.MarkMove, store.MarkMoveArgs{RecordID: record, AccountID: golem.InputValueOf(f.current.id)})
			}, []string{"BILL"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fixture := c.prepare(t)
			fixture.regroup(t)
			record := fixture.recordID(t, c.account(fixture), c.line)
			if got := fixture.eventsToCheck(t)[record]; got != c.doubt {
				t.Fatalf("before deciding, %s needs a look for %q, want %q", c.line, got, c.doubt)
			}

			c.decide(t, fixture, record)
			fixture.regroup(t)

			doubts := fixture.eventsToCheck(t)
			for _, line := range c.cleared {
				if event := fixture.eventOf(t, recordOn(t, fixture, line)); event.doubt != store.DoubtNone {
					t.Errorf("after deciding, %s is still %q", line, event.doubt)
				}
			}
			if len(doubts) != 0 {
				t.Errorf("after deciding, %d events still need a look: %v", len(doubts), doubts)
			}
		})
	}
}

func recordOn(t *testing.T, f ledgerFixture, entryReference string) golem.UUID {
	t.Helper()
	for _, account := range []syncAccount{f.current, f.card, f.savings} {
		for _, record := range storedRecords(t, f.syncFixture, account) {
			if record.identityKey == "ref:"+entryReference {
				return record.id
			}
		}
	}
	t.Fatalf("no line %s", entryReference)
	return golem.UUID{}
}

package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func (f ledgerFixture) countedFaces(t *testing.T) map[golem.UUID]bool {
	t.Helper()
	rows, err := f.env.System.Events.FindMany(context.Background(),
		store.Events.Where(golem.And(store.Events.UserID.Eq(f.user.ID), store.CountedEvents())),
		store.Events.Select(store.Events.FaceRecordID))
	if err != nil {
		t.Fatalf("read counted events: %v", err)
	}
	faces := map[golem.UUID]bool{}
	for _, row := range rows {
		face, _ := golem.Value(row, store.Events.FaceRecordID).Get()
		faces[face] = true
	}
	return faces
}

func TestPossibleMovesMovesAndPendingEventsAreNotCounted(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	pending := ledgerLine("PEND", "2026-11-20", "9.00", "DBIT", "Shop", "CARTE 20/11/26 SHOP")
	pending.Status = "PDNG"
	fixture.mixedLedger(t)
	fixture.bankSends(t, fixture.current, ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.bankSends(t, fixture.card, pending)
	fixture.regroup(t)
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "WIRE")); event.doubt != store.DoubtPossibleMove {
		t.Fatalf("mirror pair without evidence = %+v, want a possible move", event)
	}

	counted := fixture.countedFaces(t)

	for _, excluded := range []golem.UUID{
		fixture.recordID(t, fixture.current, "WIRE"), fixture.recordID(t, fixture.savings, "BACK"),
		fixture.recordID(t, fixture.current, "MOVE-OUT"), fixture.recordID(t, fixture.card, "PEND"),
	} {
		if counted[excluded] {
			t.Errorf("event of %s is counted in totals", excluded)
		}
	}
	for _, included := range []string{"SNCF-1", "SNCF-2", "SALARY", "RON"} {
		if !counted[fixture.recordID(t, fixture.current, included)] {
			t.Errorf("event of %s is not counted", included)
		}
	}
}

func TestARejectedAmexBillIsNeverCounted(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.card,
		ledgerLine("PAID", "2026-04-24", "5327.16", "CRDT", "", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI"),
		ledgerLine("REJECTED", "2026-04-24", "5327.16", "DBIT", "", "REJET DE PRELEVEMENT PAR LA BANQUE"),
	)
	fixture.regroup(t)

	event := fixture.eventOf(t, fixture.recordID(t, fixture.card, "PAID"))
	if event.kind != store.EventMove || event.moveKind != store.MoveReturnedDebit || len(event.records) != 2 || len(fixture.countedFaces(t)) != 0 {
		t.Fatalf("rejected Amex bill = %+v, want one uncounted returned-debit move", event)
	}
}

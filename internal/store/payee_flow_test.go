package store_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const payeeFlowQuery = `query PayeeFlow($payeeKey: String!) {
  groupByEvents(by: [currency], where: { payeeKey: { equals: $payeeKey }, counted: { equals: true } }) {
    key { currency }
    count
    sum { spend received }
    min { date }
    max { date }
  }
}`

type payeeFlowGroup struct {
	Key   struct{ Currency string }
	Count json.Number
	Sum   struct{ Spend, Received string }
	Min   struct{ Date string }
	Max   struct{ Date string }
}

func payeeFlowOf(t *testing.T, env *storetest.Env, user storetest.TestUser, payeeKey string) []payeeFlowGroup {
	t.Helper()
	body := graphQLResponse(t, env, user, payeeFlowQuery, map[string]any{"payeeKey": payeeKey})
	var response struct {
		Data struct {
			GroupByEvents []payeeFlowGroup
		}
		Errors []json.RawMessage
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil || len(response.Errors) > 0 {
		t.Fatalf("payee flow for %s: %s", payeeKey, body)
	}
	return response.Data.GroupByEvents
}

func (f ledgerFixture) shopAndSalaryLedger(t *testing.T) {
	t.Helper()
	pending := ledgerLine("SNCF-PEND", "2026-11-25", "9.00", "DBIT", "SNCF", "CARTE 25/11/26 SNCF")
	pending.Status = "PDNG"
	f.bankSends(t, f.current,
		ledgerLine("SNCF-1", "2026-11-01", "40.00", "DBIT", "SNCF", "CARTE 01/11/26 SNCF"),
		ledgerLine("SNCF-2", "2026-11-09", "15.00", "CRDT", "SNCF", "SNCF REMBOURSEMENT"),
		ledgerLine("SNCF-3", "2025-06-10", "25.00", "DBIT", "SNCF", "CARTE 10/06/25 SNCF"),
		ledgerLine("SALARY", "2026-11-28", "3000.00", "CRDT", "Employer SAS", "VIR SEPA SALAIRE"),
		ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"),
	)
	f.bankSends(t, f.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	f.bankSends(t, f.card, pending)
	f.regroup(t)
}

func (f ledgerFixture) kindOf(t *testing.T, account syncAccount, entryReference string) store.EventKind {
	t.Helper()
	return f.eventOf(t, f.recordID(t, account, entryReference)).kind
}

func TestPayeeFlowNetsRefundsAgainstPurchasesAndSkipsUncountedLines(t *testing.T) {
	alice := newLedgerFixture(t, "alice")
	alice.shopAndSalaryLedger(t)
	if kinds := []store.EventKind{alice.kindOf(t, alice.current, "SNCF-1"), alice.kindOf(t, alice.current, "SNCF-2"), alice.kindOf(t, alice.current, "SALARY")}; kinds[0] != store.EventPurchase || kinds[1] != store.EventRefund || kinds[2] != store.EventIncome {
		t.Fatalf("fixture kinds = %v, want purchase, refund, income", kinds)
	}
	if event := alice.eventOf(t, alice.recordID(t, alice.current, "WIRE")); event.doubt != store.DoubtPossibleMove {
		t.Fatalf("mirror pair = %+v, want a possible move", event)
	}
	sncf := alice.eventOf(t, alice.recordID(t, alice.current, "SNCF-1")).payeeKey
	wire := alice.eventOf(t, alice.recordID(t, alice.current, "WIRE")).payeeKey
	salary := alice.eventOf(t, alice.recordID(t, alice.current, "SALARY")).payeeKey

	shop := payeeFlowOf(t, alice.env, alice.user, sncf)
	income := payeeFlowOf(t, alice.env, alice.user, salary)
	moved := payeeFlowOf(t, alice.env, alice.user, wire)

	if len(shop) != 1 || shop[0].Key.Currency != "EUR" || shop[0].Sum.Spend != "50" || shop[0].Sum.Received != "0" || shop[0].Count != "3" ||
		shop[0].Min.Date != "2025-06-10" || shop[0].Max.Date != "2026-11-09" {
		t.Fatalf("SNCF flow = %+v, want 40 + 25 - 15 paid over 3 counted lines from 2025-06-10 to 2026-11-09", shop)
	}
	if len(income) != 1 || income[0].Sum.Received != "3000" || income[0].Sum.Spend != "0" || income[0].Count != "1" {
		t.Fatalf("salary flow = %+v, want 3000 received", income)
	}
	if len(moved) != 0 {
		t.Fatalf("possible move flow = %+v, want nothing counted", moved)
	}
}

func TestPayeeFlowNeverCountsAnotherUsersLines(t *testing.T) {
	env := newSyncEnv(t)
	alice := ledgerFixtureIn(t, env, "alice")
	bob := ledgerFixtureIn(t, env, "bob")
	alice.shopAndSalaryLedger(t)
	bob.shopAndSalaryLedger(t)
	bob.bankSends(t, bob.current, ledgerLine("SNCF-BOB", "2026-11-20", "500.00", "DBIT", "SNCF", "CARTE 20/11/26 SNCF"))
	bob.regroup(t)
	sncf := alice.eventOf(t, alice.recordID(t, alice.current, "SNCF-1")).payeeKey

	shop := payeeFlowOf(t, env, alice.user, sncf)

	if len(shop) != 1 || shop[0].Sum.Spend != "50" || shop[0].Count != "3" {
		t.Fatalf("alice's SNCF flow = %+v, want only her 50 over 3 lines", shop)
	}
}

func TestThePayeeProfileSaysWhichWayTheMoneyLeadsAndWhetherAnyWasPaidOrReceived(t *testing.T) {
	alice := newLedgerFixture(t, "alice")
	alice.shopAndSalaryLedger(t)
	statsOf := func(record string) string {
		payeeKey := alice.eventOf(t, alice.recordID(t, alice.current, record)).payeeKey
		return graphQLResponse(t, alice.env, alice.user, `query Stats($payeeKey: String!) { payeeProfile(payeeKey: $payeeKey) { flow { leading paidAny receivedAny } } }`, map[string]any{"payeeKey": payeeKey})
	}

	if shop := statsOf("SNCF-1"); !strings.Contains(shop, `"flow":{"leading":"paid","paidAny":true,"receivedAny":false}`) {
		t.Fatalf("SNCF stats = %s, want paid leading, paid only", shop)
	}
	if salary := statsOf("SALARY"); !strings.Contains(salary, `"flow":{"leading":"received","paidAny":false,"receivedAny":true}`) {
		t.Fatalf("salary stats = %s, want received leading, received only", salary)
	}
	if moved := statsOf("WIRE"); !strings.Contains(moved, `"flow":null`) {
		t.Fatalf("possible move stats = %s, want none, since nothing is counted", moved)
	}
}

func TestStoredFlowColumnsAgreeWithTheCountingRuleOnEveryEvent(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.shopAndSalaryLedger(t)
	rows, err := fixture.env.System.Events.FindMany(context.Background(),
		store.Events.Where(store.Events.UserID.Eq(fixture.user.ID)),
		store.Events.Select(store.Events.Kind, store.Events.Status, store.Events.Doubt, store.Events.Amount, store.Events.Counted, store.Events.Spend, store.Events.Received))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	if len(rows) < 8 {
		t.Fatalf("fixture produced %d events, want the mixed and shop ledgers", len(rows))
	}
	for _, row := range rows {
		kind, _ := golem.Value(row, store.Events.Kind).Get()
		status, _ := golem.Value(row, store.Events.Status).Get()
		doubt, _ := golem.Value(row, store.Events.Doubt).Get()
		amount, _ := golem.Value(row, store.Events.Amount).Get()
		counted, _ := golem.Value(row, store.Events.Counted).Get()
		spend, _ := golem.Value(row, store.Events.Spend).Get()
		received, _ := golem.Value(row, store.Events.Received).Get()
		wantCounted := status == store.RecordBooked && doubt != store.DoubtPossibleMove &&
			(kind == store.EventPurchase || kind == store.EventRefund || kind == store.EventIncome)
		wantSpend, wantReceived := "0", "0"
		switch {
		case wantCounted && kind == store.EventPurchase:
			wantSpend = amount.String()
		case wantCounted && kind == store.EventRefund:
			wantSpend = "-" + amount.String()
		case wantCounted && kind == store.EventIncome:
			wantReceived = amount.String()
		}
		if counted != wantCounted || spend.String() != wantSpend || received.String() != wantReceived {
			t.Errorf("%s %s %s %s: counted=%v spend=%s received=%s, want %v %s %s", kind, status, doubt, amount, counted, spend, received, wantCounted, wantSpend, wantReceived)
		}
	}
}

func TestTheWriterStoresTheCountingRuleForEveryKindStatusAndDoubt(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	kinds := []store.EventKind{store.EventPurchase, store.EventRefund, store.EventIncome, store.EventMove}
	statuses := []store.RecordStatus{store.RecordBooked, store.RecordPending, store.RecordCancelled}
	doubts := []store.EventDoubt{store.DoubtNone, store.DoubtPossibleDuplicate, store.DoubtPossibleMove, store.DoubtOtherSideUnknown, store.DoubtBillOrRefund}
	for _, kind := range kinds {
		for _, status := range statuses {
			for _, doubt := range doubts {
				id, err := store.WriteEventOf(ctx, env.System, alice.ID, kind, status, doubt, 12_340)
				if err != nil {
					t.Fatalf("write %s %s %s: %v", kind, status, doubt, err)
				}
				row, err := env.System.Events.FindUnique(ctx, store.Events.ByID.Value(id), store.Events.Select(store.Events.Counted, store.Events.Spend, store.Events.Received))
				if err != nil {
					t.Fatalf("read %s %s %s: %v", kind, status, doubt, err)
				}
				counted, _ := golem.Value(row, store.Events.Counted).Get()
				spend, _ := golem.Value(row, store.Events.Spend).Get()
				received, _ := golem.Value(row, store.Events.Received).Get()
				wantCounted := status == store.RecordBooked && doubt != store.DoubtPossibleMove && kind != store.EventMove
				wantSpend, wantReceived := "0", "0"
				switch {
				case wantCounted && kind == store.EventPurchase:
					wantSpend = "12.34"
				case wantCounted && kind == store.EventRefund:
					wantSpend = "-12.34"
				case wantCounted && kind == store.EventIncome:
					wantReceived = "12.34"
				}
				if counted != wantCounted || spend.String() != wantSpend || received.String() != wantReceived {
					t.Errorf("%s %s %s: counted=%v spend=%s received=%s, want %v %s %s", kind, status, doubt, counted, spend, received, wantCounted, wantSpend, wantReceived)
				}
			}
		}
	}
}

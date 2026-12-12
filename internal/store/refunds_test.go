package store_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/store"
)

func (f ledgerFixture) travelPurchaseAndRefund(t *testing.T, purchasedOn string) {
	t.Helper()
	f.bankSends(t, f.card,
		ledgerLine("FLIGHT", purchasedOn, "300.00", "DBIT", "Skyline Air", "SKYLINE AIR"),
		ledgerLine("CREDIT", "2026-12-10", "210.15", "CRDT", "Skyline Air", "SKYLINE AIR"),
	)
	f.payeeCategory(t, "skylineair", f.categoryNamed(t, "Travel"))
}

func TestRefundsNetAgainstTheirCategoryInEveryTotal(t *testing.T) {
	fixture := newLedgerFixture(t, "leo")
	fixture.travelPurchaseAndRefund(t, "2026-12-01")
	groceries := ledgerLine("FOOD", "2026-12-02", "50.00", "DBIT", "", "CARTE 02/12/26 CARREFOUR CITY")
	groceries.MerchantCategoryCode = groceryStoreCode
	fixture.bankSends(t, fixture.current,
		groceries,
		ledgerLine("SALARY", "2026-12-03", "1000.00", "CRDT", "Employer Company", "VIR SEPA SALAIRE"),
	)
	fixture.regroup(t)

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 12)
	if month.received != "1000" || month.spent != "139.85" {
		t.Errorf("month received %s spent %s, want 1000 received and 139.85 spent net of the refund", month.received, month.spent)
	}
	if month.categories["Travel"] != "89.85" || month.categories["Groceries"] != "50" {
		t.Errorf("category totals = %v, want Travel 89.85 and Groceries 50", month.categories)
	}
	whole := flowByDirection(flowTotalsOf(t, fixture.env, fixture.user, store.FlowBucketNone, "2026-12-01", "2026-12-31"))
	if whole[store.DirectionCredit] != "1000" || whole[store.DirectionDebit] != "139.85" {
		t.Errorf("flow totals = %v, want the same 1000 received and 139.85 spent", whole)
	}
	for _, flow := range flowTotalsOf(t, fixture.env, fixture.user, store.FlowBucketDay, "2026-12-01", "2026-12-31") {
		if flow.Bucket.String() == "2026-12-10" && (flow.Direction != store.DirectionDebit || flow.Total.String() != "-210.15") {
			t.Errorf("refund day = %+v, want the refund shown as -210.15 spent", flow)
		}
	}
}

func TestRefundLargerThanTheMonthsCategorySpendingShowsAsNegative(t *testing.T) {
	fixture := newLedgerFixture(t, "leo")
	fixture.travelPurchaseAndRefund(t, "2026-11-20")
	fixture.regroup(t)

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 12)
	if month.spent != "-210.15" || month.categories["Travel"] != "-210.15" || month.received != "" {
		t.Fatalf("december = %+v, want a -210.15 Travel total and nothing received", month)
	}
}

func TestARefundCorrectionNetsACreditAgainstItsPayeesCategory(t *testing.T) {
	fixture := newLedgerFixture(t, "leo")
	fixture.bankSends(t, fixture.card,
		ledgerLine("FLIGHT", "2026-12-01", "300.00", "DBIT", "Skyline Air", "SKYLINE AIR"),
		ledgerLine("BIGGER", "2026-12-10", "400.00", "CRDT", "Skyline Air", "SKYLINE AIR"),
	)
	fixture.payeeCategory(t, "skylineair", fixture.categoryNamed(t, "Travel"))
	fixture.regroup(t)
	if month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 12); month.received != "400" || month.spent != "300" {
		t.Fatalf("before the correction = %+v, want the larger credit received as income", month)
	}

	correct(t, fixture, store.MarkRefund, store.RecordCorrectionArgs{RecordID: fixture.recordID(t, fixture.card, "BIGGER")})

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 12)
	if month.received != "" || month.spent != "-100" || month.categories["Travel"] != "-100" {
		t.Fatalf("after the correction = %+v, want the credit netted against Travel and nothing received", month)
	}
}

func TestAnIncomeCorrectionTakesACreditOutOfSpending(t *testing.T) {
	fixture := newLedgerFixture(t, "leo")
	fixture.travelPurchaseAndRefund(t, "2026-12-01")
	fixture.regroup(t)

	correct(t, fixture, store.MarkIncome, store.RecordCorrectionArgs{RecordID: fixture.recordID(t, fixture.card, "CREDIT")})

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 12)
	if month.received != "210.15" || month.spent != "300" {
		t.Fatalf("december = %+v, want the credit received and the flight spent in full", month)
	}
}

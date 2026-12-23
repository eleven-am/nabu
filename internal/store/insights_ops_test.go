package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func insightsErrorOf(t *testing.T, err error) *golem.Error {
	t.Helper()
	var failure *golem.Error
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a golem error", err)
	}
	return failure
}

type insightsSummaryRow struct {
	direction store.Direction
	currency  string
	total     string
	count     int32
}

func insightsRows(entries []store.MonthlySummaryEntry) []insightsSummaryRow {
	rows := make([]insightsSummaryRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, insightsSummaryRow{direction: entry.Direction, currency: entry.Currency, total: entry.Total.String(), count: entry.Count})
	}
	return rows
}

func insightsDecimal(t *testing.T, text string) string {
	t.Helper()
	value, err := golem.ParseDecimal(text)
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	return value.String()
}

func (f categoryFixture) monthlySummary(t *testing.T, year, month int32) store.MonthlySummaryResult {
	t.Helper()
	f.regroup(t)
	summary, err := store.MonthlySummary(context.Background(), f.env.Caller(t, f.owner, store.ScopeRead), store.MonthlySummaryArgs{Year: year, Month: month})
	if err != nil {
		t.Fatalf("monthly summary: %v", err)
	}
	return summary
}

type monthTotals struct {
	received, spent string
	categories      map[string]string
}

func monthTotalsOf(t *testing.T, env *storetest.Env, user storetest.TestUser, year, month int32) monthTotals {
	t.Helper()
	caller := env.Caller(t, user, store.ScopeRead)
	summary, err := store.Query(context.Background(), caller, store.MonthlySummary, store.MonthlySummaryArgs{Year: year, Month: month})
	if err != nil {
		t.Fatalf("monthly summary: %v", err)
	}
	totals := monthTotals{categories: map[string]string{}}
	for _, entry := range summary.Entries {
		if entry.Direction == store.DirectionCredit {
			totals.received = entry.Total.String()
		} else {
			totals.spent = entry.Total.String()
		}
	}
	names := categoryNamesOf(t, caller)
	for _, category := range summary.Categories {
		name := "-"
		if category.Category != nil {
			id, _ := golem.Value(*category.Category, store.Categories.ID).Get()
			name = names[id]
		}
		totals.categories[name] = category.Total.String()
	}
	return totals
}

func categoryNamesOf(t *testing.T, caller *store.Caller[store.Principal]) map[golem.UUID]string {
	t.Helper()
	rows, err := caller.Categories.FindMany(context.Background(),
		store.Categories.Where(golem.All[store.Category]()), store.Categories.Select(store.Categories.ID, store.Categories.Name))
	if err != nil {
		t.Fatalf("list categories: %v", err)
	}
	names := map[golem.UUID]string{}
	for _, row := range rows {
		id, _ := golem.Value(row, store.Categories.ID).Get()
		names[id], _ = golem.Value(row, store.Categories.Name).Get()
	}
	return names
}

func flowTotalsOf(t *testing.T, env *storetest.Env, user storetest.TestUser, by store.FlowBucket, from, to string) []store.FlowTotal {
	t.Helper()
	first, err := golem.ParseDate(from)
	if err != nil {
		t.Fatal(err)
	}
	last, err := golem.ParseDate(to)
	if err != nil {
		t.Fatal(err)
	}
	flows, err := store.Query(context.Background(), env.Caller(t, user, store.ScopeRead), store.FlowTotals, store.FlowTotalsArgs{By: by, Currency: "EUR", From: first, To: last})
	if err != nil {
		t.Fatalf("flow totals: %v", err)
	}
	return flows
}

func flowByDirection(flows []store.FlowTotal) map[store.Direction]string {
	byDirection := map[store.Direction]string{}
	for _, flow := range flows {
		byDirection[flow.Direction] = flow.Total.String()
	}
	return byDirection
}

func TestMonthlySummaryGroupsByDirectionAndCurrencyWithExactSums(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	for _, p := range []payment{
		{payee: "Aardvark", date: "2026-11-30", amount: "999.00"},
		{payee: "Bakery", date: "2026-12-01", amount: "0.10"},
		{payee: "Cobbler", date: "2026-12-15", amount: "0.20"},
		{payee: "Dentist", date: "2026-12-31", amount: "20.205"},
		{payee: "Embassy", date: "2026-12-10", amount: "5.50", currency: "USD"},
		{payee: "Fondation", date: "2026-12-02", amount: "100.00", direction: store.DirectionCredit},
		{payee: "Garage", date: "2027-01-01", amount: "888.00"},
	} {
		alice.pay(t, p)
	}

	summary := alice.monthlySummary(t, 2026, 12)

	if summary.Year != 2026 || summary.Month != 12 {
		t.Fatalf("summary period = %d-%d, want 2026-12", summary.Year, summary.Month)
	}
	want := []insightsSummaryRow{
		{store.DirectionCredit, "EUR", insightsDecimal(t, "100.00"), 1},
		{store.DirectionDebit, "EUR", insightsDecimal(t, "20.505"), 3},
		{store.DirectionDebit, "USD", insightsDecimal(t, "5.50"), 1},
	}
	got := insightsRows(summary.Entries)
	if len(got) != len(want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("entry %d = %+v, want %+v", index, got[index], want[index])
		}
	}
}

func TestMonthlySummaryOfAnEmptyMonthHasNoEntries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	summary, err := store.MonthlySummary(context.Background(), env.Caller(t, alice, store.ScopeRead), store.MonthlySummaryArgs{Year: 2026, Month: 2})
	if err != nil {
		t.Fatalf("monthly summary: %v", err)
	}
	if len(summary.Entries) != 0 {
		t.Fatalf("empty month has entries %+v", summary.Entries)
	}
}

func TestMonthlySummaryRejectsInvalidPeriodsInsteadOfNormalising(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeRead)

	for _, period := range []store.MonthlySummaryArgs{
		{Year: 2026, Month: 0},
		{Year: 2026, Month: 13},
		{Year: 2026, Month: -1},
		{Year: 0, Month: 6},
		{Year: -5, Month: 6},
		{Year: 10000, Month: 1},
		{Year: 9999, Month: 12},
	} {
		_, err := store.MonthlySummary(context.Background(), caller, period)
		if err == nil {
			t.Fatalf("period %+v was accepted", period)
		}
		failure := insightsErrorOf(t, err)
		if failure.Code != golem.CodeBadUserInput || failure.Reason != "INVALID_PERIOD" {
			t.Fatalf("period %+v failed with %s/%s, want BAD_USER_INPUT/INVALID_PERIOD", period, failure.Code, failure.Reason)
		}
	}
}

func TestMonthlySummaryExcludesOtherUsersEvents(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	bob := newCategoryFixture(t, env, "bob")
	alice.pay(t, payment{payee: "Shop", date: "2026-12-05", amount: "10.00"})
	bob.pay(t, payment{payee: "Shop", date: "2026-12-06", amount: "70.00"})
	bob.pay(t, payment{payee: "Cafe", date: "2026-12-07", amount: "5.00"})
	bob.regroup(t)

	got := insightsRows(alice.monthlySummary(t, 2026, 12).Entries)

	want := []insightsSummaryRow{{store.DirectionDebit, "EUR", insightsDecimal(t, "10.00"), 1}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("alice sees %+v, want %+v", got, want)
	}
}

func TestTotalsNeverCountMovesOrPossibleMoves(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.bankSends(t, fixture.current, ledgerLine("WIRE", "2026-11-15", "300.00", "DBIT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.bankSends(t, fixture.savings, ledgerLine("BACK", "2026-11-15", "300.00", "CRDT", "Jean Dupont", "VIR SEPA Jean Dupont"))
	fixture.regroup(t)

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11)
	flows := flowByDirection(flowTotalsOf(t, fixture.env, fixture.user, store.FlowBucketNone, "2026-11-01", "2026-11-30"))

	if month.received != "3000" || month.spent != "100" {
		t.Errorf("november received %s spent %s, want 3000 and 100 without the move or the possible move", month.received, month.spent)
	}
	if flows[store.DirectionCredit] != "3000" || flows[store.DirectionDebit] != "100" {
		t.Errorf("flow totals = %v, want the same 3000 in and 100 out", flows)
	}
}

func TestTransfersPeopleAndLoansPurchasesCountAsSpending(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	transfers, people, loans := fixture.categoryNamed(t, "Transfers"), fixture.categoryNamed(t, "People"), fixture.categoryNamed(t, "Loans")
	fixture.bankSends(t, fixture.current,
		ledgerLine("REMIT", "2026-11-02", "50.00", "DBIT", "Remitly", "REMITLY"),
		ledgerLine("RON", "2026-11-03", "20.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"),
		ledgerLine("LOAN", "2026-11-04", "300.00", "DBIT", "", "ECHEANCE PRET"),
	)
	fixture.payeeCategory(t, "remitly", transfers)
	fixture.payeeCategory(t, "ronweasley", people)
	fixture.regroup(t)
	if loan := fixture.eventOf(t, fixture.recordID(t, fixture.current, "LOAN")); loan.category.Value != loans {
		t.Fatalf("loan repayment = %+v, want it filed under Loans", loan)
	}

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11)

	if month.spent != "370" || month.categories["Transfers"] != "50" || month.categories["People"] != "20" || month.categories["Loans"] != "300" {
		t.Fatalf("november = %+v, want 370 spent across Transfers 50, People 20 and Loans 300", month)
	}
}

func TestANonExactRepaymentNetsAgainstThePayeesCategory(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	people := fixture.categoryNamed(t, "People")
	fixture.bankSends(t, fixture.current,
		ledgerLine("SENT", "2026-11-03", "100.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"),
		ledgerLine("BACK", "2026-11-20", "40.00", "CRDT", "Ron Weasley", "VIR SEPA Ron"),
	)
	fixture.payeeCategory(t, "ronweasley", people)
	fixture.regroup(t)

	month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11)

	if month.received != "" || month.spent != "60" || month.categories["People"] != "60" {
		t.Fatalf("november = %+v, want Ron's 40 back netted against People: 60 spent, nothing received", month)
	}
}

func TestPendingEventsAreCountedOnlyOnceBooked(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	pending := ledgerLine("COFFEE", "2026-11-05", "4.50", "DBIT", "Cafe", "CARTE 05/11/26 CAFE")
	pending.Status = "PDNG"
	fixture.bankSends(t, fixture.card, pending)
	fixture.regroup(t)

	if month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11); month.spent != "" {
		t.Fatalf("pending month = %+v, want nothing spent yet", month)
	}

	booked := pending
	booked.Status = "BOOK"
	fixture.bankSends(t, fixture.card, booked)
	fixture.regroup(t)

	if month := monthTotalsOf(t, fixture.env, fixture.user, 2026, 11); month.spent != "4.5" {
		t.Fatalf("booked month = %+v, want the coffee counted once", month)
	}
}

func TestFlowTotalsBucketEventsByTheirDate(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("BREAD", "2026-11-02", "3.00", "DBIT", "Bakery", "CARTE 02/11/26 BAKERY"),
		ledgerLine("CAKE", "2026-11-02", "7.00", "DBIT", "Bakery", "CARTE 02/11/26 BAKERY"),
		ledgerLine("BOOK", "2026-11-04", "12.00", "DBIT", "Bookshop", "CARTE 04/11/26 BOOKSHOP"),
		ledgerLine("PAY", "2026-11-04", "500.00", "CRDT", "Employer SAS", "VIR SEPA SALAIRE"),
	)
	fixture.regroup(t)

	days := map[string]string{}
	for _, flow := range flowTotalsOf(t, fixture.env, fixture.user, store.FlowBucketDay, "2026-11-01", "2026-11-30") {
		if flow.Bucket == nil {
			t.Fatalf("day flow %+v has no bucket", flow)
		}
		days[flow.Bucket.String()+" "+string(flow.Direction)] = flow.Total.String()
	}

	want := map[string]string{"2026-11-02 DBIT": "10", "2026-11-04 DBIT": "12", "2026-11-04 CRDT": "500"}
	if len(days) != len(want) {
		t.Fatalf("day flows = %v, want %v", days, want)
	}
	for key, total := range want {
		if days[key] != total {
			t.Fatalf("day flows = %v, want %v", days, want)
		}
	}
}

func TestFlowTotalsRefuseAPeriodWithMoreGroupsThanTheyCanReturn(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	firstDay := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	lines := make([]enablebanking.TransactionEntry, 0, 801)
	for offset := range 801 {
		lines = append(lines, ledgerLine(fmt.Sprintf("DAY-%d", offset), firstDay.AddDate(0, 0, offset).Format(time.DateOnly), "1.00", "DBIT", "Bakery", "CARTE BAKERY"))
	}
	fixture.bankSends(t, fixture.current, lines...)
	fixture.regroup(t)
	from, to := day(t, "2023-01-01"), day(t, "2025-03-12")

	_, byDay := store.Query(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), store.FlowTotals, store.FlowTotalsArgs{By: store.FlowBucketDay, Currency: "EUR", From: from, To: to})
	byMonth, monthErr := store.Query(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), store.FlowTotals, store.FlowTotalsArgs{By: store.FlowBucketMonth, Currency: "EUR", From: from, To: to})
	_, categorised := store.Query(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), store.CategoryTotals, store.CategoryTotalsArgs{Currency: "EUR", From: from, To: to})

	assert.ErrorContains(t, byDay, "the period spans more than 800 groups of totals")
	assert.Equal(t, "flowTotals", insightsErrorOf(t, byDay).Operation)
	assert.NoError(t, monthErr)
	assert.Len(t, byMonth, 27)
	assert.NoError(t, categorised)
}

func accountFlowsOf(t *testing.T, fixture ledgerFixture, account syncAccount) map[string]string {
	t.Helper()
	return accountFlowsIn(t, fixture, account, "EUR", "2026-11-01", "2026-12-31")
}

func accountFlowsIn(t *testing.T, fixture ledgerFixture, account syncAccount, currency, from, to string) map[string]string {
	t.Helper()
	first, _ := golem.ParseDate(from)
	last, _ := golem.ParseDate(to)
	flows, err := store.Query(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), store.FlowTotals,
		store.FlowTotalsArgs{By: store.FlowBucketNone, Currency: currency, From: first, To: last, Account: golem.InputValueOf(account.id)})
	if err != nil {
		t.Fatalf("flow totals of %s: %v", account.id, err)
	}
	named := map[string]string{}
	for _, flow := range flows {
		name := map[store.Direction]string{store.DirectionCredit: "in", store.DirectionDebit: "out"}[flow.Direction]
		if flow.Transfer {
			name = "moved " + name
		}
		named[name] = flow.Total.String()
	}
	return named
}

func TestFlowTotalsOfOneAccountKeepOwnTransfersApartFromSpending(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	current := accountFlowsOf(t, fixture, fixture.current)
	savings := accountFlowsOf(t, fixture, fixture.savings)
	everything := flowByDirection(flowTotalsOf(t, fixture.env, fixture.user, store.FlowBucketNone, "2026-11-01", "2026-11-30"))

	if len(current) != 3 || current["in"] != "3000" || current["out"] != "100" || current["moved out"] != "200" {
		t.Errorf("current account flows = %v, want 3000 in, 100 out and the 200 moved to savings apart", current)
	}
	if len(savings) != 1 || savings["moved in"] != "200" {
		t.Errorf("savings account flows = %v, want only the 200 moved in, counted as neither income nor spending", savings)
	}
	if len(everything) != 2 || everything[store.DirectionCredit] != "3000" || everything[store.DirectionDebit] != "100" {
		t.Errorf("flows of every account = %v, want 3000 in and 100 out with no transfers", everything)
	}
}

func (f ledgerFixture) cardRepaidFromCurrentSeenOnlyOnTheCard(t *testing.T) {
	t.Helper()
	repayment := ledgerLine("REPAY", "2026-12-05", "500.00", "CRDT", "Alice", "REMBOURSEMENT CARTE")
	repayment.DebtorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76current"}
	f.bankSends(t, f.card, repayment)
	f.regroup(t)
}

func TestFlowTotalsOfOneAccountCountAOneSidedCreditMoveAsMovedIn(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardRepaidFromCurrentSeenOnlyOnTheCard(t)

	repayment := fixture.eventOf(t, fixture.recordID(t, fixture.card, "REPAY"))
	if repayment.kind != store.EventMove || repayment.direction != store.DirectionCredit || len(repayment.records) != 1 {
		t.Fatalf("repayment = %+v, want a one-sided credit move", repayment)
	}
	card := accountFlowsIn(t, fixture, fixture.card, "EUR", "2026-12-01", "2026-12-31")
	if len(card) != 1 || card["moved in"] != "500" {
		t.Errorf("card account flows = %v, want only the 500 repayment moved in", card)
	}
}

func TestFlowTotalsOfOneAccountCountExactlyTheEventsItsListShows(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardPurchaseSeenTwice(t)
	fixture.regroup(t)

	for _, account := range []syncAccount{fixture.current, fixture.card} {
		listed := fixture.feed(t, map[string]any{"account": account.id.String()})
		flows := accountFlowsIn(t, fixture, account, "EUR", "2026-12-01", "2026-12-31")
		if len(listed) != 1 || flows["out"] != "4.2" {
			t.Errorf("account %s lists %v and counts %v, want the one card purchase listed and its 4.20 counted", account.id, listed, flows)
		}
	}
}

func TestFlowTotalsOfOneAccountShowAnExchangeInTheCurrencyThatLandedOnIt(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	dollars := fixture.addTypedAccount(t, "dollars", "USD", "CACC")
	arrivedLine := ledgerLine("IN", "2026-12-02", "108.00", "CRDT", "Leo", "Payment from Leo")
	arrivedLine.TransactionAmount.Currency = "USD"
	fixture.bankSends(t, fixture.current, ledgerLine("OUT", "2026-12-01", "100.00", "DBIT", "Leo", "VIR SEPA LEO"))
	fixture.bankSends(t, dollars, arrivedLine)
	fixture.regroup(t)
	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: fixture.recordID(t, dollars, "IN"), OtherRecordID: fixture.recordID(t, fixture.current, "OUT")})

	euros := accountFlowsIn(t, fixture, fixture.current, "EUR", "2026-12-01", "2026-12-31")
	landed := accountFlowsIn(t, fixture, dollars, "USD", "2026-12-01", "2026-12-31")

	if len(euros) != 1 || euros["moved out"] != "100" {
		t.Errorf("euro account flows = %v, want only the 100 euros moved out", euros)
	}
	if len(landed) != 1 || landed["moved in"] != "108" {
		t.Errorf("dollar account flows = %v, want only the 108 dollars that landed on it moved in", landed)
	}
}

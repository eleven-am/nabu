package store_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const monthTotalsQuery = `query MonthTotals($account: UUID, $direction: Direction, $from: Date, $to: Date, $min: Decimal, $max: Decimal, $text: String, $category: String, $payee: String) {
  monthTotals(account: $account, direction: $direction, from: $from, to: $to, min: $min, max: $max, text: $text, category: $category, payee: $payee) {
    month currency spent received
  }
}`

type monthTotal struct {
	Month    string  `json:"month"`
	Currency string  `json:"currency"`
	Spent    *string `json:"spent"`
	Received *string `json:"received"`
}

func figure(amount string) *string {
	return &amount
}

func (f ledgerFixture) monthTotals(t *testing.T, filters map[string]any) []monthTotal {
	t.Helper()
	response := graphQLResponse(t, f.env, f.user, monthTotalsQuery, filters)
	var decoded struct {
		Data struct {
			MonthTotals []monthTotal `json:"monthTotals"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(response), &decoded), response)
	require.Empty(t, decoded.Errors, response)
	return decoded.Data.MonthTotals
}

func (f ledgerFixture) netflixEveryMonth(t *testing.T) {
	t.Helper()
	f.bankSends(t, f.current,
		ledgerLine("N1", "2026-11-05", "9.99", "DBIT", "Netflix", "NETFLIX.COM"),
		ledgerLine("N2", "2026-12-05", "9.99", "DBIT", "Netflix", "NETFLIX.COM 12"),
	)
}

func TestMonthTotalsAreTheCountedFlowOfEachMonthNewestFirstWithoutOwnTransfers(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.netflixEveryMonth(t)
	fixture.regroup(t)

	assert.Equal(t, []monthTotal{
		{Month: "2026-12-01", Currency: "EUR", Spent: figure("9.99"), Received: figure("0")},
		{Month: "2026-11-01", Currency: "EUR", Spent: figure("109.99"), Received: figure("3000")},
	}, fixture.monthTotals(t, nil), "the 200 moved to savings is neither spent nor received")
}

func TestMonthTotalsUseTheFiltersOfTheTransactionList(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.netflixEveryMonth(t)
	fixture.regroup(t)
	people := fixture.categoryCalled(t, "People")

	assert.Equal(t, []string{"NETFLIX.COM", "NETFLIX.COM 12"}, fixture.feed(t, map[string]any{"payee": "netflix"}))
	assert.Equal(t, []monthTotal{
		{Month: "2026-12-01", Currency: "EUR", Spent: figure("9.99"), Received: figure("0")},
		{Month: "2026-11-01", Currency: "EUR", Spent: figure("9.99"), Received: figure("0")},
	}, fixture.monthTotals(t, map[string]any{"payee": "netflix"}))

	assert.Equal(t, []string{"VIR SEPA Ron"}, fixture.feed(t, map[string]any{"category": people.String()}))
	assert.Equal(t, []monthTotal{{Month: "2026-11-01", Currency: "EUR", Spent: figure("100"), Received: figure("0")}}, fixture.monthTotals(t, map[string]any{"category": people.String()}))

	assert.Equal(t, []monthTotal{{Month: "2026-12-01", Currency: "EUR", Spent: figure("9.99"), Received: figure("0")}}, fixture.monthTotals(t, map[string]any{"from": "2026-12-01"}))
	assert.Empty(t, fixture.monthTotals(t, map[string]any{"account": fixture.savings.id.String()}), "the savings account only saw a move between the user's own accounts")
}

func TestMonthTotalsShowOnlyTheSideOfTheChosenDirection(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	assert.Equal(t, []monthTotal{{Month: "2026-11-01", Currency: "EUR", Received: figure("3000")}}, fixture.monthTotals(t, map[string]any{"direction": "CRDT"}),
		"money in: the SNCF refund must not show as a negative spend")
	assert.Equal(t, []monthTotal{{Month: "2026-11-01", Currency: "EUR", Spent: figure("140")}}, fixture.monthTotals(t, map[string]any{"direction": "DBIT"}),
		"money out: the SNCF ticket and Ron, nothing received")
}

func TestMonthTotalsRejectTheSameFiltersTheListRejects(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")

	assert.Contains(t, graphQLResponse(t, fixture.env, fixture.user, monthTotalsQuery, map[string]any{"category": "groceries"}), "category must be a category id or none")
	assert.Contains(t, graphQLResponse(t, fixture.env, fixture.user, monthTotalsQuery, map[string]any{"payee": "nobody"}), "UNKNOWN_PAYEE")
}

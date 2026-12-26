package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

func TestEventRowsNameTheirKindsOfMove(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	toSavings := ledgerLine("OUT", "2026-11-03", "200.00", "DBIT", "Me", "VIR SEPA Epargne")
	toSavings.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	fixture.bankSends(t, fixture.current, toSavings)
	fixture.regroup(t)

	page := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{})

	require.Len(t, page.Items, 1)
	assert.Equal(t, "move", page.Items[0].Kind)
	assert.Equal(t, "transfer", page.Items[0].MoveKind)
	assert.Equal(t, "oneSidedMove", page.Items[0].GroupedBy)
}

func (f ledgerFixture) shownDirections(t *testing.T, filters map[string]any) map[string]string {
	t.Helper()
	variables := map[string]any{"take": 60}
	for name, value := range filters {
		variables[name] = value
	}
	shown := map[string]string{}
	for _, item := range fetchFeedPage(t, f.env, f.user, variables).Items {
		shown[item.Description] = "none"
		if item.ShownDirection != nil {
			shown[item.Description] = item.ShownDirection.Direction
		}
	}
	return shown
}

func TestTransactionFeedShowsAOneSidedCreditMoveAsMoneyInOnItsAccount(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardRepaidFromCurrentSeenOnlyOnTheCard(t)

	onCard := fixture.shownDirections(t, map[string]any{"account": fixture.card.id.String()})
	everywhere := fixture.shownDirections(t, nil)

	assert.Equal(t, map[string]string{"REMBOURSEMENT CARTE": "CRDT"}, onCard)
	assert.Equal(t, map[string]string{"REMBOURSEMENT CARTE": "none"}, everywhere)
}

func TestTransactionFeedShowsATwoSidedMoveFromTheViewedAccountsSide(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	fromCurrent := fixture.shownDirections(t, map[string]any{"account": fixture.current.id.String()})
	fromSavings := fixture.shownDirections(t, map[string]any{"account": fixture.savings.id.String()})

	moved := fixture.eventOf(t, fixture.recordID(t, fixture.savings, "MOVE-IN"))
	require.Equal(t, store.EventMove, moved.kind)
	assert.Equal(t, "DBIT", fromCurrent[moved.description])
	assert.Equal(t, "CRDT", fromSavings[moved.description])
}

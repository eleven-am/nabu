package mcpapi_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type namedTransaction struct {
	EventID            string `json:"event_id"`
	Kind               string `json:"kind"`
	PayeeKey           string `json:"payee_key"`
	AccountID          string `json:"account_id"`
	AccountName        string `json:"account_name"`
	CounterAccountID   string `json:"counter_account_id"`
	CounterAccountName string `json:"counter_account_name"`
	Recurring          *struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Frequency string `json:"frequency"`
	} `json:"recurring"`
	Category *struct{ Name string }
}

type namedTransactionPage struct {
	Transactions []namedTransaction `json:"transactions"`
}

func listNovember(t *testing.T, c *client, extra map[string]any) []namedTransaction {
	t.Helper()
	arguments := map[string]any{"from": "2026-11-01", "to": "2026-11-30"}
	for key, value := range extra {
		arguments[key] = value
	}
	var page struct {
		Feed namedTransactionPage `json:"transaction_feed"`
	}
	c.succeed(t, "list_transactions", arguments, &page)
	return page.Feed.Transactions
}

func TestListTransactionsLinksAPaymentToItsRecurringCharge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	bookMonthly(t, env, l, "netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")
	l.post(t, env, booking{external: "once", date: "2026-11-06", amount: "12.00", direction: store.DirectionDebit, merchant: "bakery"})
	reconcileFor(t, env, alice)
	c := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, alice, store.ScopeRead))
	var charges recurringCharges
	c.succeed(t, "recurring_charges", map[string]any{}, &charges)

	links := map[string]namedTransaction{}
	for _, listed := range listNovember(t, c, nil) {
		links[listed.PayeeKey] = listed
	}

	netflix := links["netflix"].Recurring
	if len(charges.Charges) != 1 || netflix == nil || netflix.ID != charges.Charges[0].ID || netflix.Frequency != "monthly" || netflix.Name != "Netflix" {
		t.Fatalf("netflix link = %+v, charges = %+v, want the monthly Netflix charge", netflix, charges.Charges)
	}
	if links["bakery"].Recurring != nil {
		t.Fatalf("one-off purchase carries a recurring link: %+v", links["bakery"].Recurring)
	}

}

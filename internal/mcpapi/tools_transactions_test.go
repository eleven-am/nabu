package mcpapi_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/enablebanking"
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
	BankLines []struct {
		AccountID   string `json:"account_id"`
		AccountName string `json:"account_name"`
	} `json:"bank_lines"`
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
	var page namedTransactionPage
	c.succeed(t, "list_transactions", arguments, &page)
	return page.Transactions
}

func TestListTransactionsNamesTheAccountOfAPurchaseAndItsBankLine(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "4.20", direction: store.DirectionDebit, merchant: "coffee"})

	listed := listNovember(t, connect(t, env, alice, store.ScopeRead), nil)

	if len(listed) != 1 || listed[0].AccountName != "Boursorama" || len(listed[0].BankLines) != 1 || listed[0].BankLines[0].AccountName != "Boursorama" {
		t.Fatalf("listed = %+v, want the purchase and its bank line named by their account", listed)
	}
	if listed[0].CounterAccountID != "" || listed[0].CounterAccountName != "" || listed[0].Recurring != nil {
		t.Fatalf("purchase = %+v, want no counter account and no recurring link", listed[0])
	}
}

func TestListTransactionsShowsBothSidesOfAMoveBetweenOwnAccounts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	current := seedLedger(t, env, alice, "Checking")
	savings := current.savings(t, env, "FR76savings")
	out := enablebanking.TransactionEntry{
		EntryReference: "move-out", Status: "BOOK", BookingDate: "2026-11-03",
		TransactionAmount: enablebanking.Amount{Amount: "200.00", Currency: "EUR"}, CreditDebitIndicator: "DBIT",
		RemittanceInfo: enablebanking.FlexString("VIR SEPA Epargne"), Creditor: &enablebanking.Party{Name: "Me"},
		CreditorAccount: &enablebanking.AccountIdentifier{IBAN: "FR76savings"},
	}
	current.send(t, env, out)
	savings.post(t, env, booking{external: "move-in", date: "2026-11-03", amount: "200.00", direction: store.DirectionCredit, merchant: "Me"})

	listed := listNovember(t, connect(t, env, alice, store.ScopeRead), map[string]any{"account_id": current.accountID.String()})

	if len(listed) != 1 || listed[0].Kind != "move" || len(listed[0].BankLines) != 2 {
		t.Fatalf("listed = %+v, want one move carrying both bank lines", listed)
	}
	move := listed[0]
	sides := map[string]string{move.AccountID: move.AccountName, move.CounterAccountID: move.CounterAccountName}
	if sides[current.accountID.String()] != "Boursorama" || sides[savings.accountID.String()] != "Boursorama EUR savings" {
		t.Fatalf("move = %+v, want the current account and the savings account named on either side", move)
	}
	for _, line := range move.BankLines {
		if line.AccountName != sides[line.AccountID] {
			t.Fatalf("bank line %+v is not named like its account", line)
		}
	}
}

func TestListTransactionsLinksAPaymentToItsRecurringCharge(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	bookMonthly(t, env, l, "netflix", "7.00", "2026-09-05", "2026-10-05", "2026-11-05")
	l.post(t, env, booking{external: "once", date: "2026-11-06", amount: "12.00", direction: store.DirectionDebit, merchant: "bakery"})
	reconcileFor(t, env, alice)
	c := connect(t, env, alice, store.ScopeRead)
	var charges recurringCharges
	c.succeed(t, "recurring_charges", nil, &charges)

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

	declared := connectDeclaredMCP(t, env, apiKeyPrincipal(t, env, alice, store.ScopeRead))
	var page struct {
		Feed namedTransactionPage `json:"transaction_feed"`
	}
	declared.succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30"}, &page)
	for _, transaction := range page.Feed.Transactions {
		want := links[transaction.PayeeKey].Recurring
		if !reflect.DeepEqual(want, transaction.Recurring) {
			t.Errorf("recurring link for %q = %+v, want %+v", transaction.PayeeKey, transaction.Recurring, want)
		}
	}

}

func TestLinkPayeeFilesAPayeeUnderAnotherPayee(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "9.00", direction: store.DirectionDebit, merchant: "netflix"})
	l.post(t, env, booking{external: "t2", date: "2026-11-02", amount: "9.00", direction: store.DirectionDebit, merchant: "nflxdigital"})
	c := connect(t, env, alice, store.ScopeReadWrite)

	var linked struct {
		Linked bool `json:"linked"`
	}
	c.succeed(t, "link_payee", map[string]any{"payee": "nflxdigital", "same_as": "Netflix"}, &linked)

	listed := listNovember(t, c, nil)
	if !linked.Linked || len(listed) != 2 || listed[0].PayeeKey != "netflix" || listed[1].PayeeKey != "netflix" {
		t.Fatalf("linked = %v, listed = %+v, want both payments under netflix", linked.Linked, listed)
	}
}

func TestLinkPayeeIsRefusedToReadCredentials(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "9.00", direction: store.DirectionDebit, merchant: "netflix"})
	l.post(t, env, booking{external: "t2", date: "2026-11-02", amount: "9.00", direction: store.DirectionDebit, merchant: "nflxdigital"})
	c := connect(t, env, alice, store.ScopeRead)

	text := c.refused(t, "link_payee", map[string]any{"payee": "nflxdigital", "same_as": "netflix"})

	if !strings.Contains(text, "this credential has read scope; this tool needs read_write") {
		t.Fatalf("read credential saw %q, want the read_write refusal", text)
	}
	if listed := listNovember(t, c, map[string]any{"payee": "nflxdigital"}); len(listed) != 1 || listed[0].PayeeKey != "nflxdigital" {
		t.Fatalf("refused link still changed the payee: %+v", listed)
	}
}

func TestLinkPayeeRefusesAnotherUsersTargetWithoutChangingTheLedger(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedLedger(t, env, alice, "Checking").post(t, env, booking{
		external: "alice-debit", date: "2026-11-01", amount: "9.00", direction: store.DirectionDebit, merchant: "Fixture source",
	})
	seedLedger(t, env, bob, "Checking").post(t, env, booking{
		external: "bob-debit", date: "2026-11-01", amount: "9.00", direction: store.DirectionDebit, merchant: "Fixture target",
	})
	client := connect(t, env, alice, store.ScopeReadWrite)
	refused := client.refused(t, "link_payee", map[string]any{"payee": "Fixture source", "same_as": "Fixture target"})
	if !strings.Contains(refused, "no payment goes to this payee") {
		t.Fatalf("unknown target refused with %q", refused)
	}
	if listed := listNovember(t, client, map[string]any{"payee": "Fixture source"}); len(listed) != 1 || listed[0].PayeeKey != "fixturesource" {
		t.Fatalf("refused link changed the original payment: %+v", listed)
	}
}

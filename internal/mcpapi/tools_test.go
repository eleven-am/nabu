package mcpapi_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestMain(m *testing.M) {
	os.Exit(storetest.Run(m))
}

var readTools = []string{
	"list_accounts", "get_balance_history", "list_transactions", "monthly_summary", "recurring_charges", "list_categories",
	"list_bank_connections", "sync_status", "list_banks", "list_invites",
	"get_statement", "get_receipt", "list_tabs", "get_tab_pdf",
}

var writeTools = []string{
	"request_sync", "start_bank_connection", "create_invite", "revoke_invite",
	"create_category", "update_category", "delete_category", "assign_category", "reset_category",
	"mark_recurring", "dismiss_recurring", "restore_recurring", "link_payee",
	"create_tab", "add_to_tab", "remove_from_tab",
}

type accountList struct {
	Accounts []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		Bank            string `json:"bank"`
		ConnectionState string `json:"connection_state"`
		LatestBalances  []struct {
			Type   string `json:"type"`
			Amount string `json:"amount"`
			AsOf   string `json:"as_of"`
		} `json:"latest_balances"`
	} `json:"accounts"`
}

type connectionList struct {
	Connections []struct {
		ID      string `json:"id"`
		State   string `json:"state"`
		Current bool   `json:"current"`
	} `json:"connections"`
}

type transactionPage struct {
	Transactions []struct {
		EventID        string `json:"event_id"`
		Date           string `json:"date"`
		Kind           string `json:"kind"`
		Amount         string `json:"amount"`
		Direction      string `json:"direction"`
		PayeeKey       string `json:"payee_key"`
		PayeeName      string `json:"payee_name"`
		CategoryID     string `json:"category_id"`
		Category       string `json:"category"`
		CategoryReason string `json:"category_reason"`
		BankLines      []struct {
			ID         string `json:"id"`
			Date       string `json:"date"`
			Amount     string `json:"amount"`
			Remittance string `json:"remittance_information"`
		} `json:"bank_lines"`
	} `json:"transactions"`
	NextCursor string `json:"next_cursor"`
}

func TestServerListsEveryPlannedToolWithReadOnlyHintsOnReadsOnly(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	c := connect(t, env, alice, store.ScopeRead)

	listed, err := c.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	readOnly := map[string]bool{}
	for _, tool := range listed.Tools {
		readOnly[tool.Name] = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	}
	if len(readOnly) != len(readTools)+len(writeTools) {
		t.Fatalf("server lists %d tools, want %d: %v", len(readOnly), len(readTools)+len(writeTools), readOnly)
	}
	for _, name := range readTools {
		if !readOnly[name] {
			t.Errorf("read tool %s is missing or lacks ReadOnlyHint", name)
		}
	}
	for _, name := range writeTools {
		if hint, listed := readOnly[name]; !listed || hint {
			t.Errorf("write tool %s is missing or carries ReadOnlyHint", name)
		}
	}
}

func TestReadToolsReturnOnlyTheCallersRows(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	aliceLedger := seedLedger(t, env, alice, "Alice checking")
	bobLedger := seedLedger(t, env, bob, "Bob checking")
	aliceLedger.post(t, env, booking{external: "a1", date: "2026-11-02", amount: "10.00", direction: store.DirectionDebit, merchant: "alicecafe"})
	bobLedger.post(t, env, booking{external: "b1", date: "2026-11-02", amount: "99.00", direction: store.DirectionDebit, merchant: "bobshop"})
	aliceLedger.balance(t, env, "CLBD", "2026-11-02", "100.000")
	bobLedger.balance(t, env, "CLBD", "2026-11-02", "999.000")
	c := connect(t, env, alice, store.ScopeRead)

	var accounts accountList
	c.succeed(t, "list_accounts", nil, &accounts)
	if len(accounts.Accounts) != 1 || accounts.Accounts[0].Name != "Boursorama" {
		t.Fatalf("list_accounts returned %+v, want only Alice's account", accounts.Accounts)
	}

	var page transactionPage
	c.succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30"}, &page)
	if len(page.Transactions) != 1 || page.Transactions[0].PayeeKey != "alicecafe" || page.Transactions[0].PayeeName != "Alicecafe" {
		t.Fatalf("list_transactions returned %+v, want only Alice's booking named by its counterparty", page.Transactions)
	}
	_, err := env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(alice.ID), store.PayeeIdentities.PayeeKey.Create("alicecafe"),
		store.PayeeIdentities.DisplayName.Create("Alice's Café"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByDescriptor),
		store.PayeeIdentities.Domain.Create("")))
	if err != nil {
		t.Fatalf("identify alice's payee: %v", err)
	}
	c.succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30"}, &page)
	if len(page.Transactions) != 1 || page.Transactions[0].PayeeName != "Alice's Café" {
		t.Fatalf("list_transactions returned %+v, want the payee's saved name", page.Transactions)
	}

	var history struct {
		Balances []struct{ Amount string } `json:"balances"`
	}
	c.succeed(t, "get_balance_history", map[string]any{"account_id": bobLedger.accountID.String(), "from": "2026-11-01", "to": "2026-11-30"}, &history)
	if len(history.Balances) != 0 {
		t.Fatalf("get_balance_history exposed Bob's balances to Alice: %+v", history.Balances)
	}

	var connections struct {
		Connections []struct {
			Bank         string `json:"bank"`
			AccountCount int    `json:"account_count"`
		} `json:"connections"`
	}
	c.succeed(t, "list_bank_connections", nil, &connections)
	if len(connections.Connections) != 1 || connections.Connections[0].AccountCount != 1 {
		t.Fatalf("list_bank_connections returned %+v, want Alice's single connection with one account", connections.Connections)
	}

	var runs struct {
		Runs []struct{ ID string } `json:"runs"`
	}
	c.succeed(t, "sync_status", nil, &runs)
	if len(runs.Runs) != 0 {
		t.Fatalf("sync_status returned runs for a user who never synced: %+v", runs.Runs)
	}
}

func TestListAccountsReportsLatestBalancePerType(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.balance(t, env, "CLBD", "2026-11-01", "50.000")
	l.balance(t, env, "CLBD", "2026-11-03", "70.500")
	l.balance(t, env, "ITAV", "2026-11-02", "65.000")
	c := connect(t, env, alice, store.ScopeRead)

	var accounts accountList
	c.succeed(t, "list_accounts", nil, &accounts)

	got := map[string]string{}
	for _, balance := range accounts.Accounts[0].LatestBalances {
		got[balance.Type] = balance.Amount + "@" + balance.AsOf
	}
	want := map[string]string{"CLBD": "70.500@2026-11-03", "ITAV": "65.000@2026-11-02"}
	if len(got) != len(want) || got["CLBD"] != want["CLBD"] || got["ITAV"] != want["ITAV"] {
		t.Fatalf("latest balances = %v, want %v", got, want)
	}
}

func TestListAccountsReportsNoLatestBalancesForAFillerOnlyAccount(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Debit card")
	l.balance(t, env, "OTHR", "2026-11-02", "0.000")
	l.balance(t, env, "OTHR", "2026-11-03", "0.000")
	c := connect(t, env, alice, store.ScopeRead)

	var accounts accountList
	c.succeed(t, "list_accounts", nil, &accounts)

	if len(accounts.Accounts) != 1 || len(accounts.Accounts[0].LatestBalances) != 0 {
		t.Fatalf("accounts = %+v, want the card listed with no latest balances", accounts.Accounts)
	}
}

func TestListAccountsHidesInactiveConnectionsUnlessAsked(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	_, err := env.System.BankSessions.Update(context.Background(),
		store.BankSessions.ByID.Value(l.sessionID),
		store.BankSessions.Update(store.BankSessions.Status.Set(store.SessionExpired)))
	if err != nil {
		t.Fatalf("expire session: %v", err)
	}
	c := connect(t, env, alice, store.ScopeRead)

	var hidden, shown accountList
	c.succeed(t, "list_accounts", nil, &hidden)
	c.succeed(t, "list_accounts", map[string]any{"include_inactive": true}, &shown)

	if len(hidden.Accounts) != 0 {
		t.Errorf("default listing returned %d accounts of an expired connection", len(hidden.Accounts))
	}
	if len(shown.Accounts) != 1 || shown.Accounts[0].ConnectionState != "expired" {
		t.Errorf("include_inactive returned %+v, want the expired account", shown.Accounts)
	}
}

func TestConnectionToolsTreatAConnectionPastItsEndAsExpiredBeforeItsStatusCatchesUp(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	_, err := env.System.BankSessions.Update(context.Background(),
		store.BankSessions.ByID.Value(l.sessionID),
		store.BankSessions.Update(store.BankSessions.ValidUntil.Set(env.Clock.Now().Add(-time.Minute))))
	if err != nil {
		t.Fatalf("end session: %v", err)
	}
	c := connect(t, env, alice, store.ScopeRead)

	var hidden, shown accountList
	c.succeed(t, "list_accounts", nil, &hidden)
	c.succeed(t, "list_accounts", map[string]any{"include_inactive": true}, &shown)
	var connections connectionList
	c.succeed(t, "list_bank_connections", nil, &connections)

	if len(hidden.Accounts) != 0 {
		t.Errorf("default listing returned %+v from a connection past its end", hidden.Accounts)
	}
	if len(shown.Accounts) != 1 || shown.Accounts[0].ConnectionState != "expired" {
		t.Errorf("include_inactive returned %+v, want the account as expired", shown.Accounts)
	}
	if len(connections.Connections) != 1 || connections.Connections[0].State != "expired" || !connections.Connections[0].Current {
		t.Errorf("list_bank_connections returned %+v, want one current expired connection", connections.Connections)
	}
}

func TestListBankConnectionsMarksTheCurrentConnectionOfEachBankAndItsState(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	_, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(alice.ID), store.BankSessions.ExternalSessionID.Create("session-alice-renewed"),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(90*24*time.Hour))))
	if err != nil {
		t.Fatalf("renew session: %v", err)
	}
	c := connect(t, env, alice, store.ScopeRead)

	var connections connectionList
	c.succeed(t, "list_bank_connections", nil, &connections)

	states := map[bool]string{}
	for _, connection := range connections.Connections {
		if connection.ID == l.sessionID.String() && connection.Current {
			t.Fatalf("the older connection is marked current: %+v", connections.Connections)
		}
		states[connection.Current] = connection.State
	}
	if len(connections.Connections) != 2 || states[true] != "active" || states[false] != "expiring" {
		t.Fatalf("list_bank_connections returned %+v, want the renewed connection current and active beside the expiring one", connections.Connections)
	}
}

func TestGetBalanceHistoryReturnsOnlyTheRequestedRange(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.balance(t, env, "CLBD", "2026-10-31", "10.000")
	l.balance(t, env, "CLBD", "2026-11-01", "20.000")
	l.balance(t, env, "CLBD", "2026-11-02", "30.000")
	l.balance(t, env, "CLBD", "2026-11-03", "40.000")
	c := connect(t, env, alice, store.ScopeRead)

	var history struct {
		Balances []struct {
			Amount string `json:"amount"`
			AsOf   string `json:"as_of"`
		} `json:"balances"`
	}
	c.succeed(t, "get_balance_history", map[string]any{"account_id": l.accountID.String(), "from": "2026-11-01", "to": "2026-11-02"}, &history)

	if len(history.Balances) != 2 || history.Balances[0].AsOf != "2026-11-01" || history.Balances[1].Amount != "30.000" {
		t.Fatalf("history = %+v, want 2026-11-01 and 2026-11-02 ascending", history.Balances)
	}
}

func TestRangeToolsRejectBadDatesAndOversizedRanges(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	c := connect(t, env, alice, store.ScopeRead)
	account := l.accountID.String()

	cases := []struct {
		name      string
		tool      string
		arguments map[string]any
		message   string
	}{
		{"transactions over 366 days", "list_transactions", map[string]any{"from": "2025-01-01", "to": "2026-01-02"}, "366 days"},
		{"transactions reversed range", "list_transactions", map[string]any{"from": "2026-02-01", "to": "2026-01-01"}, "before from"},
		{"transactions malformed date", "list_transactions", map[string]any{"from": "yesterday", "to": "2026-01-01"}, "YYYY-MM-DD"},
		{"balances over 366 days", "get_balance_history", map[string]any{"account_id": account, "from": "2025-01-01", "to": "2026-01-02"}, "366 days"},
		{"balances malformed account", "get_balance_history", map[string]any{"account_id": "nope", "from": "2026-01-01", "to": "2026-01-02"}, "UUID"},
		{"transactions limit above 200", "list_transactions", map[string]any{"from": "2026-01-01", "to": "2026-01-02", "limit": 201}, "limit"},
		{"transactions unknown direction", "list_transactions", map[string]any{"from": "2026-01-01", "to": "2026-01-02", "direction": "SIDEWAYS"}, "CRDT or DBIT"},
		{"transactions malformed amount", "list_transactions", map[string]any{"from": "2026-01-01", "to": "2026-01-02", "min_amount": "lots"}, "decimal"},
		{"sync status limit above 20", "sync_status", map[string]any{"limit": 21}, "limit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := c.refused(t, tc.tool, tc.arguments)
			if !strings.Contains(text, tc.message) {
				t.Fatalf("error %q does not mention %q", text, tc.message)
			}
		})
	}
}

func TestListTransactionsPagesNewestFirstThroughTheCursor(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "1.00", direction: store.DirectionDebit, merchant: "one"})
	l.post(t, env, booking{external: "t2", date: "2026-11-02", amount: "2.00", direction: store.DirectionDebit, merchant: "two"})
	l.post(t, env, booking{external: "t3", date: "2026-11-03", amount: "3.00", direction: store.DirectionDebit, merchant: "three"})
	c := connect(t, env, alice, store.ScopeRead)
	window := map[string]any{"from": "2026-11-01", "to": "2026-11-30", "limit": 2}

	var first transactionPage
	c.succeed(t, "list_transactions", window, &first)
	if len(first.Transactions) != 2 || first.Transactions[0].PayeeKey != "three" || first.Transactions[1].PayeeKey != "two" || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want three and two with a cursor", first)
	}

	window["cursor"] = first.NextCursor
	var second transactionPage
	c.succeed(t, "list_transactions", window, &second)
	if len(second.Transactions) != 1 || second.Transactions[0].PayeeKey != "one" || second.NextCursor != "" {
		t.Fatalf("second page = %+v, want only one and no cursor", second)
	}
}

func TestListTransactionsNestsTheBankLinesOfEachEvent(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "4.20", direction: store.DirectionDebit, merchant: "coffee"})
	c := connect(t, env, alice, store.ScopeRead)

	var page transactionPage
	c.succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30"}, &page)

	if len(page.Transactions) != 1 || page.Transactions[0].Kind != "purchase" || len(page.Transactions[0].BankLines) != 1 {
		t.Fatalf("page = %+v, want one purchase event with its one bank line", page.Transactions)
	}
	if line := page.Transactions[0].BankLines[0]; line.Amount != "4.200" || line.Date != "2026-11-01" || line.Remittance != "CARTE coffee" {
		t.Fatalf("bank line = %+v", line)
	}
}

func TestListTransactionsRefusesCursorsThatAreForeignOrMalformed(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	seedLedger(t, env, alice, "Checking").post(t, env, booking{external: "a1", date: "2026-11-01", amount: "1.00", direction: store.DirectionDebit, merchant: "one"})
	seedLedger(t, env, bob, "Checking").post(t, env, booking{external: "b1", date: "2026-11-01", amount: "1.00", direction: store.DirectionDebit, merchant: "two"})
	var bobs transactionPage
	connect(t, env, bob, store.ScopeRead).succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30"}, &bobs)
	foreign := bobs.Transactions[0].EventID
	c := connect(t, env, alice, store.ScopeRead)

	cases := []struct {
		name   string
		cursor string
	}{
		{"another user's event id", foreign},
		{"an id that exists nowhere", golem.UUID{7}.String()},
		{"text that is not an id", "not-a-cursor"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := c.refused(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-11-30", "cursor": tc.cursor})
			if !strings.Contains(text, "cursor") || strings.Contains(text, foreign) {
				t.Fatalf("error %q should name the cursor argument only", text)
			}
		})
	}
}

func TestListTransactionsFiltersByDirectionAmountAndPayee(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-01", amount: "5.00", direction: store.DirectionDebit, merchant: "netflix"})
	l.post(t, env, booking{external: "t2", date: "2026-11-02", amount: "50.00", direction: store.DirectionDebit, merchant: "netflix"})
	l.post(t, env, booking{external: "t3", date: "2026-11-03", amount: "50.00", direction: store.DirectionCredit, merchant: "employer"})
	c := connect(t, env, alice, store.ScopeRead)
	base := func(extra map[string]any) map[string]any {
		arguments := map[string]any{"from": "2026-11-01", "to": "2026-11-30"}
		for key, value := range extra {
			arguments[key] = value
		}
		return arguments
	}
	payeesOf := func(arguments map[string]any) []string {
		var page transactionPage
		c.succeed(t, "list_transactions", arguments, &page)
		var payees []string
		for _, entry := range page.Transactions {
			payees = append(payees, entry.PayeeKey+":"+entry.Amount)
		}
		slices.Sort(payees)
		return payees
	}

	if got := payeesOf(base(map[string]any{"direction": "CRDT"})); !slices.Equal(got, []string{"employer:50.000"}) {
		t.Errorf("credit filter = %v", got)
	}
	if got := payeesOf(base(map[string]any{"min_amount": "10", "max_amount": "60", "direction": "DBIT"})); !slices.Equal(got, []string{"netflix:50.000"}) {
		t.Errorf("amount window = %v", got)
	}
	if got := payeesOf(base(map[string]any{"payee": "NetFlix"})); !slices.Equal(got, []string{"netflix:5.000", "netflix:50.000"}) {
		t.Errorf("payee filter = %v, want both netflix events through the payee key", got)
	}
	if got := payeesOf(base(map[string]any{"account_id": golem.UUID{1}.String()})); len(got) != 0 {
		t.Errorf("unknown account filter = %v, want none", got)
	}
	if got := payeesOf(base(map[string]any{"account_id": l.accountID.String()})); len(got) != 3 {
		t.Errorf("own account filter = %v, want all three", got)
	}
}

func TestSyncStatusReturnsTheCallersRunsUpToTheLimit(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	for _, job := range []string{"job-1", "job-2", "job-3"} {
		_, err := env.System.SyncRuns.Create(context.Background(), store.SyncRuns.Create(
			store.SyncRuns.UserID.Create(alice.ID), store.SyncRuns.JobID.Create(job), store.SyncRuns.Trigger.Create(store.TriggerManual)))
		if err != nil {
			t.Fatalf("create run %s: %v", job, err)
		}
		env.Clock.Advance(1)
	}
	c := connect(t, env, alice, store.ScopeRead)

	var runs struct {
		Runs []struct {
			Trigger string `json:"trigger"`
			Status  string `json:"status"`
		} `json:"runs"`
	}
	c.succeed(t, "sync_status", map[string]any{"limit": 2}, &runs)

	if len(runs.Runs) != 2 || runs.Runs[0].Trigger != "manual" || runs.Runs[0].Status != "queued" {
		t.Fatalf("runs = %+v, want two queued manual runs", runs.Runs)
	}
}

func TestCreateInviteIsRefusedToMembers(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)
	c := connect(t, env, member, store.ScopeReadWrite)

	text := c.refused(t, "create_invite", nil)

	if strings.Contains(text, "internal") {
		t.Fatalf("refusal %q reads as an internal failure, want a policy refusal", text)
	}
}

func TestCreateInviteNamesTheNeededScopeOnlyForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)

	readText := connect(t, env, member, store.ScopeRead).refused(t, "create_invite", nil)
	writeText := connect(t, env, member, store.ScopeReadWrite).refused(t, "create_invite", nil)

	if !strings.Contains(readText, "this credential has read scope; this tool needs read_write") {
		t.Fatalf("read credential saw %q, want the read_write refusal", readText)
	}
	if strings.Contains(writeText, "read_write") {
		t.Fatalf("read_write credential saw %q, want the generic forbidden refusal", writeText)
	}
}

func TestListInvitesIsRefusedToMembers(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)
	c := connect(t, env, member, store.ScopeRead)

	c.refused(t, "list_invites", nil)
}

func TestWriteToolsNameTheNeededScopeForReadCredentials(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "admin", store.RoleAdmin)
	c := connect(t, env, admin, store.ScopeRead)

	for _, tool := range []struct {
		name      string
		arguments map[string]any
	}{
		{"request_sync", nil},
		{"create_invite", nil},
		{"start_bank_connection", map[string]any{"aspsp_name": "Boursorama", "country": "FR"}},
		{"revoke_invite", map[string]any{"id": golem.UUID{1}.String()}},
	} {
		t.Run(tool.name, func(t *testing.T) {
			text := c.refused(t, tool.name, tool.arguments)
			if !strings.Contains(text, "read_write") {
				t.Fatalf("refusal %q does not name the needed read_write scope", text)
			}
		})
	}
}

func TestAnInternalFailureShowsNoCauseToTheClient(t *testing.T) {
	env := storetest.New(t)
	ghost := store.InternalPrincipal(golem.UUID{9}, store.ScopeRead)
	c := connectPrincipal(t, env, ghost)

	text := c.refused(t, "list_accounts", nil)

	if text != "internal error" && text != "authentication required" {
		t.Fatalf("client saw %q, want a fixed message", text)
	}
	if text == "internal error" && !strings.Contains(c.logs.String(), "list_accounts") {
		t.Fatalf("internal failure left no server log: %q", c.logs.String())
	}
}

func TestCreateInviteSaysWhetherItIsBeingEmailed(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")
	c := connect(t, env, admin, store.ScopeReadWrite)
	var withoutMail, withMail struct {
		Emailed bool `json:"emailed"`
	}

	c.succeed(t, "create_invite", map[string]any{"email": "first@example.test"}, &withoutMail)
	env.ConfigureMail(t, admin, smtpfake.New(t))
	c.succeed(t, "create_invite", map[string]any{"email": "second@example.test"}, &withMail)

	if withoutMail.Emailed || !withMail.Emailed {
		t.Fatalf("emailed without a mail server = %v, with one = %v; want false then true", withoutMail.Emailed, withMail.Emailed)
	}
}

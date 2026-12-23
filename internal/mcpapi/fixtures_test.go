package mcpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type client struct {
	session *mcp.ClientSession
	logs    *bytes.Buffer
}

func connect(t *testing.T, env *storetest.Env, user storetest.TestUser, scope store.Scope) *client {
	t.Helper()
	return connectPrincipal(t, env, apiKeyPrincipal(t, env, user, scope))
}

func apiKeyPrincipal(t *testing.T, env *storetest.Env, user storetest.TestUser, scope store.Scope) store.Principal {
	t.Helper()
	ctx := context.Background()
	created, err := store.Mutate(ctx, env.Caller(t, user, store.ScopeReadWrite), store.CreateApiKey, store.CreateApiKeyArgs{Name: "mcp", Scope: golem.InputValueOf(scope)})
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	principal, _, err := store.AuthenticateBearer(ctx, env.System, env.Deps, created.Key)
	if err != nil {
		t.Fatalf("authenticate api key: %v", err)
	}
	return principal
}

func connectPrincipal(t *testing.T, env *storetest.Env, principal store.Principal) *client {
	t.Helper()
	ctx := context.Background()
	logs := &bytes.Buffer{}
	server := mcpapi.NewServer(env.App, principal, slog.New(slog.NewTextHandler(logs, nil)))
	serverSide, clientSide := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &client{session: session, logs: logs}
}

type outcome struct {
	failed bool
	text   string
	body   json.RawMessage
}

func (c *client) call(t *testing.T, tool string, arguments map[string]any) outcome {
	t.Helper()
	result, err := c.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: protocol error: %v", tool, err)
	}
	found := outcome{failed: result.IsError}
	if len(result.Content) > 0 {
		if text, ok := result.Content[0].(*mcp.TextContent); ok {
			found.text = text.Text
		}
	}
	if result.StructuredContent != nil {
		body, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatalf("re-encode %s output: %v", tool, err)
		}
		found.body = body
	}
	return found
}

func (c *client) succeed(t *testing.T, tool string, arguments map[string]any, into any) {
	t.Helper()
	found := c.call(t, tool, arguments)
	if found.failed {
		t.Fatalf("%s failed: %s", tool, found.text)
	}
	if err := json.Unmarshal(found.body, into); err != nil {
		t.Fatalf("decode %s output %s: %v", tool, found.body, err)
	}
}

func (c *client) refused(t *testing.T, tool string, arguments map[string]any) string {
	t.Helper()
	found := c.call(t, tool, arguments)
	if !found.failed {
		t.Fatalf("%s succeeded, want a tool error: %s", tool, found.body)
	}
	return found.text
}

type ledger struct {
	owner     storetest.TestUser
	sessionID golem.UUID
	accountID golem.UUID
}

func seedLedger(t *testing.T, env *storetest.Env, owner storetest.TestUser, accountName string) ledger {
	t.Helper()
	ctx := context.Background()
	session, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("session-"+owner.Username),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key-"+owner.Username),
		store.Accounts.ExternalID.Create("ext-"+owner.Username), store.Accounts.IBAN.Create("FR76"+owner.Username),
		store.Accounts.Name.Create(accountName), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")),
		store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	return ledger{owner: owner, sessionID: sessionID, accountID: accountID}
}

func (l ledger) savings(t *testing.T, env *storetest.Env, iban string) ledger {
	t.Helper()
	account, err := env.System.Accounts.Create(context.Background(), store.Accounts.Create(
		store.Accounts.UserID.Create(l.owner.ID), store.Accounts.BankSessionID.Create(l.sessionID), store.Accounts.AccountKey.Create("savings-"+l.owner.Username),
		store.Accounts.ExternalID.Create("savings-ext-"+l.owner.Username), store.Accounts.IBAN.Create(iban),
		store.Accounts.Name.Create("Savings"), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("SVGS")),
		store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create savings account: %v", err)
	}
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	return ledger{owner: l.owner, sessionID: l.sessionID, accountID: accountID}
}

type booking struct {
	external  string
	date      string
	amount    string
	direction store.Direction
	merchant  string
}

func (l ledger) balance(t *testing.T, env *storetest.Env, balanceType, date, amount string) {
	t.Helper()
	day, err := golem.ParseDate(date)
	if err != nil {
		t.Fatalf("parse date %s: %v", date, err)
	}
	value, err := golem.ParseDecimal(amount)
	if err != nil {
		t.Fatalf("parse amount %s: %v", amount, err)
	}
	_, err = env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(l.owner.ID), store.Balances.AccountID.Create(l.accountID),
		store.Balances.BalanceType.Create(balanceType), store.Balances.AsOf.Create(day),
		store.Balances.Amount.Create(value), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(env.Clock.Now())))
	if err != nil {
		t.Fatalf("balance %s %s: %v", balanceType, date, err)
	}
}

func (l ledger) post(t *testing.T, env *storetest.Env, entry booking) {
	t.Helper()
	line := enablebanking.TransactionEntry{
		EntryReference: entry.external, Status: "BOOK", BookingDate: entry.date,
		TransactionAmount:    enablebanking.Amount{Amount: entry.amount, Currency: "EUR"},
		CreditDebitIndicator: "DBIT", RemittanceInfo: enablebanking.FlexString("CARTE " + entry.merchant),
		Creditor: &enablebanking.Party{Name: entry.merchant},
	}
	if entry.direction == store.DirectionCredit {
		line.CreditDebitIndicator, line.Creditor, line.Debtor = "CRDT", nil, &enablebanking.Party{Name: entry.merchant}
	}
	l.send(t, env, line)
}

func (l ledger) send(t *testing.T, env *storetest.Env, line enablebanking.TransactionEntry) {
	t.Helper()
	encoded, err := json.Marshal(line)
	if err != nil {
		t.Fatal(err)
	}
	var fetched enablebanking.TransactionEntry
	if err := json.Unmarshal(encoded, &fetched); err != nil {
		t.Fatal(err)
	}
	record, err := banking.MapRecord(fetched)
	if err != nil {
		t.Fatal(err)
	}
	fetch := store.RecordFetch{Records: []banking.MappedRecord{record}, ObservedAt: env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), env.System, l.owner.ID, l.accountID, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	if _, err := store.RegroupLedger(context.Background(), env.System, l.owner.ID); err != nil {
		t.Fatalf("regroup: %v", err)
	}
}

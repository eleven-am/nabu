package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	callbackCode     = "code-1"
	upstreamSecret   = "UPSTREAM-SECRET-MARKER"
	bankValidity     = 90 * 24 * time.Hour
	expiredBeyondTTL = 16 * time.Minute
)

type connectionFixture struct {
	env    *storetest.Env
	user   storetest.TestUser
	caller *store.Caller[store.Principal]
}

func newConnectionFixture(t *testing.T) connectionFixture {
	return newConnectionFixtureWithStoreOptions(t)
}

func newConnectionFixtureWithStoreOptions(t *testing.T, options ...storetest.Option) connectionFixture {
	t.Helper()
	env := storetest.New(t, options...)
	user := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, user, store.ScopeReadWrite)
	env.ConfigureBanking(t)
	return connectionFixture{env: env, user: user, caller: caller}
}

func (f connectionFixture) startConnection(t *testing.T) string {
	t.Helper()
	return f.startConnectionAt(t, "Boursorama", "FR")
}

func (f connectionFixture) startConnectionAt(t *testing.T, aspspName, country string) string {
	t.Helper()
	before := f.pendingStates(t)
	if len(before) > 0 {
		f.env.Clock.Advance(store.BankConnectionCooldown)
	}
	if _, err := store.Mutate(context.Background(), f.caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: aspspName, Country: country}); err != nil {
		t.Fatalf("start bank connection: %v", err)
	}
	known := make(map[string]bool, len(before))
	for _, state := range before {
		known[state] = true
	}
	for _, state := range f.pendingStates(t) {
		if !known[state] {
			return state
		}
	}
	t.Fatal("start bank connection recorded no pending state")
	return ""
}

func (f connectionFixture) pendingStates(t *testing.T) []string {
	t.Helper()
	rows, err := f.env.System.PendingConnections.FindMany(context.Background(),
		store.PendingConnections.Where(store.PendingConnections.UserID.Eq(f.user.ID)),
		store.PendingConnections.Select(store.PendingConnections.State),
	)
	if err != nil {
		t.Fatalf("read pending connections: %v", err)
	}
	states := make([]string, len(rows))
	for i, row := range rows {
		states[i], _ = golem.Value(row, store.PendingConnections.State).Get()
	}
	return states
}

func (f connectionFixture) complete(state, code string) error {
	return f.completeAs(f.user.ID, state, code)
}

func (f connectionFixture) completeAs(userID golem.UUID, state, code string) error {
	return store.CompleteConnection(context.Background(), f.env.System, f.env.Deps, userID, state, code)
}

func (f connectionFixture) connect(t *testing.T, code string, session enablebanking.SessionResponse) error {
	t.Helper()
	f.env.Bank.AddSession(code, session)
	return f.complete(f.startConnection(t), code)
}

func (f connectionFixture) mustConnectAt(t *testing.T, aspspName, code string, session enablebanking.SessionResponse) {
	t.Helper()
	f.env.Bank.AddSession(code, session)
	if err := f.complete(f.startConnectionAt(t, aspspName, "FR"), code); err != nil {
		t.Fatalf("complete connection %s at %s: %v", code, aspspName, err)
	}
}

func (f connectionFixture) mustConnect(t *testing.T, code string, session enablebanking.SessionResponse) {
	t.Helper()
	if err := f.connect(t, code, session); err != nil {
		t.Fatalf("complete connection %s: %v", code, err)
	}
}

func bankSession(id string, accounts ...enablebanking.AccountResponse) enablebanking.SessionResponse {
	return enablebanking.SessionResponse{
		SessionID: id,
		Access:    enablebanking.SessionAccess{ValidUntil: time.Date(2027, time.March, 4, 12, 0, 0, 0, time.UTC)},
		Accounts:  accounts,
	}
}

func bankAccount(uid, iban, currency, name string) enablebanking.AccountResponse {
	return enablebanking.AccountResponse{
		UID:             uid,
		AccountID:       enablebanking.AccountIdentifier{IBAN: iban},
		Name:            name,
		Currency:        currency,
		CashAccountType: "CACC",
	}
}

type storedAccount struct {
	key        string
	externalID string
	iban       string
	name       string
	currency   string
	sessionID  golem.UUID
}

func (f connectionFixture) accounts(t *testing.T) map[string]storedAccount {
	t.Helper()
	rows, err := f.env.System.Accounts.FindMany(context.Background(),
		store.Accounts.Where(store.Accounts.UserID.Eq(f.user.ID)),
		store.Accounts.Select(store.Accounts.AccountKey, store.Accounts.ExternalID, store.Accounts.IBAN, store.Accounts.Name, store.Accounts.Currency, store.Accounts.BankSessionID),
	)
	if err != nil {
		t.Fatalf("read accounts: %v", err)
	}
	accounts := make(map[string]storedAccount, len(rows))
	for _, row := range rows {
		var account storedAccount
		account.key, _ = golem.Value(row, store.Accounts.AccountKey).Get()
		account.externalID, _ = golem.Value(row, store.Accounts.ExternalID).Get()
		account.iban, _ = golem.Value(row, store.Accounts.IBAN).Get()
		account.name, _ = golem.Value(row, store.Accounts.Name).Get()
		account.currency, _ = golem.Value(row, store.Accounts.Currency).Get()
		account.sessionID, _ = golem.Value(row, store.Accounts.BankSessionID).Get()
		accounts[account.key] = account
	}
	if len(accounts) != len(rows) {
		t.Fatalf("%d account rows share %d keys", len(rows), len(accounts))
	}
	return accounts
}

func (f connectionFixture) sessionStatuses(t *testing.T) map[string]store.SessionStatus {
	t.Helper()
	rows, err := f.env.System.BankSessions.FindMany(context.Background(),
		store.BankSessions.Where(store.BankSessions.UserID.Eq(f.user.ID)),
		store.BankSessions.Select(store.BankSessions.ExternalSessionID, store.BankSessions.Status),
	)
	if err != nil {
		t.Fatalf("read bank sessions: %v", err)
	}
	statuses := make(map[string]store.SessionStatus, len(rows))
	for _, row := range rows {
		externalID, _ := golem.Value(row, store.BankSessions.ExternalSessionID).Get()
		statuses[externalID], _ = golem.Value(row, store.BankSessions.Status).Get()
	}
	return statuses
}

func (f connectionFixture) syncRunTriggers(t *testing.T) []store.SyncTrigger {
	t.Helper()
	rows, err := f.env.System.SyncRuns.FindMany(context.Background(),
		store.SyncRuns.Where(store.SyncRuns.UserID.Eq(f.user.ID)),
		store.SyncRuns.Select(store.SyncRuns.Trigger),
	)
	if err != nil {
		t.Fatalf("read sync runs: %v", err)
	}
	triggers := make([]store.SyncTrigger, len(rows))
	for i, row := range rows {
		triggers[i], _ = golem.Value(row, store.SyncRuns.Trigger).Get()
	}
	return triggers
}

func TestStartBankConnectionChecksScopeBeforeCredentials(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	args := store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}

	for _, configured := range []bool{false, true} {
		name := "credentials missing"
		if configured {
			name = "credentials configured"
			env.ConfigureBanking(t)
		}
		t.Run(name, func(t *testing.T) {
			_, err := store.Mutate(ctx, env.Caller(t, alice, store.ScopeRead), store.StartBankConnection, args)
			if !errors.Is(err, golem.CodeForbidden) {
				t.Fatalf("error = %v, want FORBIDDEN", err)
			}
		})
	}
}

func TestStartBankConnectionRecordsPendingStateAndReturnsAuthorizationURL(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.SetAuthURL("https://bank.example.test/authorize?x=1")

	authorization, err := store.Mutate(context.Background(), f.caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: " Boursorama ", Country: "fr"})

	if err != nil {
		t.Fatalf("start bank connection: %v", err)
	}
	if authorization.AuthorizationURL != "https://bank.example.test/authorize?x=1" {
		t.Fatalf("authorization url %q", authorization.AuthorizationURL)
	}
	states := f.pendingStates(t)
	if len(states) != 1 {
		t.Fatalf("%d pending connections, want 1", len(states))
	}
	requests := f.env.Bank.Requests(ebfake.StartAuth)
	if len(requests) != 1 {
		t.Fatalf("%d StartAuth calls, want 1", len(requests))
	}
	var sent enablebanking.AuthRequest
	if err := json.Unmarshal(requests[0].Body, &sent); err != nil {
		t.Fatalf("decode StartAuth body: %v", err)
	}
	if sent.State != states[0] || sent.ASPSP.Name != "Boursorama" || sent.ASPSP.Country != "FR" {
		t.Fatalf("StartAuth sent state %q aspsp %+v, want pending state %q for Boursorama/FR", sent.State, sent.ASPSP, states[0])
	}
	if sent.RedirectTo != "https://nabu.test/v1/auth/callback" || sent.PSUType != "personal" {
		t.Fatalf("StartAuth redirect %q psu %q", sent.RedirectTo, sent.PSUType)
	}
	wantValidUntil := f.env.Clock.Now().AddDate(0, 3, 0).UTC().Format(time.RFC3339)
	if sent.Access.ValidUntil != wantValidUntil {
		t.Fatalf("access valid until %q, want %q", sent.Access.ValidUntil, wantValidUntil)
	}
}

func TestStartBankConnectionPendingStateExpiresAfterFifteenMinutes(t *testing.T) {
	f := newConnectionFixture(t)
	state := f.startConnection(t)

	f.env.Clock.Advance(14 * time.Minute)
	f.env.Bank.AddSession(callbackCode, bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))
	if err := f.complete(state, callbackCode); err != nil {
		t.Fatalf("complete just before expiry: %v", err)
	}
}

func TestStartBankConnectionRefusesInvalidInputWithoutCallingTheBank(t *testing.T) {
	f := newConnectionFixture(t)
	cases := map[string]struct {
		args   store.StartBankConnectionArgs
		reason golem.Reason
	}{
		"blank bank name":    {store.StartBankConnectionArgs{AspspName: "  ", Country: "FR"}, "INVALID_BANK"},
		"overlong bank name": {store.StartBankConnectionArgs{AspspName: string(make([]byte, 256)), Country: "FR"}, "INVALID_BANK"},
		"three letter code":  {store.StartBankConnectionArgs{AspspName: "Bank", Country: "FRA"}, "INVALID_COUNTRY"},
		"digits as country":  {store.StartBankConnectionArgs{AspspName: "Bank", Country: "F1"}, "INVALID_COUNTRY"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := store.Mutate(context.Background(), f.caller, store.StartBankConnection, tc.args)
			refused := refusalOf(t, err)
			if refused.Code != golem.CodeBadUserInput || refused.Reason != tc.reason {
				t.Fatalf("refusal %s/%s, want BAD_USER_INPUT/%s", refused.Code, refused.Reason, tc.reason)
			}
		})
	}
	if calls := f.env.Bank.Calls(ebfake.StartAuth); calls != 0 {
		t.Fatalf("%d StartAuth calls for refused input", calls)
	}
	if states := f.pendingStates(t); len(states) != 0 {
		t.Fatalf("%d pending connections for refused input", len(states))
	}
}

func TestStartBankConnectionWithoutCredentialsIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	_, err := store.Mutate(context.Background(), env.Caller(t, alice, store.ScopeReadWrite), store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Bank", Country: "FR"})

	refused := refusalOf(t, err)
	if refused.Code != golem.CodeBadUserInput || refused.Reason != "NO_CREDENTIALS" {
		t.Fatalf("refusal %s/%s, want BAD_USER_INPUT/NO_CREDENTIALS", refused.Code, refused.Reason)
	}
}

func TestStartBankConnectionMapsBankClientErrorToFixedRefusal(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.Fail("/auth", ebfake.Fault{Status: http.StatusBadRequest, Body: upstreamSecret})

	_, err := store.Mutate(context.Background(), f.caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Bank", Country: "FR"})

	refused := refusalOf(t, err)
	if refused.Code != golem.CodeBadUserInput || refused.Reason != "BANK_REJECTED" {
		t.Fatalf("refusal %s/%s, want BAD_USER_INPUT/BANK_REJECTED", refused.Code, refused.Reason)
	}
	if refused.Message != "the bank connection service rejected the request" {
		t.Fatalf("refusal message %q is not the fixed message", refused.Message)
	}
}

func TestStartBankConnectionBankServerErrorIsNotShownAsInput(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.Fail("/auth", ebfake.Fault{Status: http.StatusInternalServerError, Body: upstreamSecret})

	_, err := store.Mutate(context.Background(), f.caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Bank", Country: "FR"})

	if err == nil {
		t.Fatal("bank server error was reported as success")
	}
	if errors.Is(err, golem.CodeBadUserInput) {
		t.Fatalf("bank server error %v surfaced as user input", err)
	}
}

func TestBanksListsTheCountrysBanks(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})

	banks, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: " fr "})

	if err != nil {
		t.Fatalf("banks: %v", err)
	}
	want := []store.Bank{{Name: "Boursorama", Country: "FR"}, {Name: "Qonto", Country: "FR"}}
	if len(banks) != len(want) || banks[0] != want[0] || banks[1] != want[1] {
		t.Fatalf("banks %+v, want %+v", banks, want)
	}
	if calls := f.env.Bank.Calls(ebfake.ListASPSPs); calls != 0 {
		t.Fatalf("account endpoint received %d catalogue calls", calls)
	}
}

func TestBanksRefusesInvalidCountryAndMapsBankClientError(t *testing.T) {
	f := newConnectionFixture(t)

	_, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "France"})
	if refused := refusalOf(t, err); refused.Reason != "INVALID_COUNTRY" {
		t.Fatalf("reason %s, want INVALID_COUNTRY", refused.Reason)
	}

	f.env.Bank.Fail("/aspsps", ebfake.Fault{Status: http.StatusUnprocessableEntity, Body: upstreamSecret})
	_, err = store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR"})
	refused := refusalOf(t, err)
	if refused.Reason != "BANK_REJECTED" || refused.Message != "the bank connection service rejected the request" {
		t.Fatalf("refusal %s/%q, want the fixed BANK_REJECTED message", refused.Reason, refused.Message)
	}
}

func TestAnonymousCallerCannotListBanksThroughTheSharedApp(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	banks, err := store.Query(context.Background(), f.env.Anonymous(t), store.Banks, store.BanksArgs{Country: "FR"})

	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("anonymous banks error = %v, want FORBIDDEN", err)
	}
	if len(banks) != 0 {
		t.Fatalf("anonymous caller received %d banks", len(banks))
	}
}

func TestBanksWithoutCredentialsIsRefused(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)

	_, err := store.Query(context.Background(), env.Caller(t, alice, store.ScopeRead), store.Banks, store.BanksArgs{Country: "FR"})

	if refused := refusalOf(t, err); refused.Reason != "NO_CREDENTIALS" {
		t.Fatalf("reason %s, want NO_CREDENTIALS", refused.Reason)
	}
}

func TestBankCountriesListsEachCountryOnceInOrder(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	f.env.BankCatalogue.SetASPSPs("DE", enablebanking.ASPSPEntry{Name: "N26", Country: "DE"})
	f.env.BankCatalogue.SetASPSPs("SE", enablebanking.ASPSPEntry{Name: "Nordea", Country: "SE"})

	countries, err := store.Query(context.Background(), f.caller, store.BankCountries, store.BankCountriesArgs{})

	if err != nil {
		t.Fatalf("bank countries: %v", err)
	}
	want := []store.BankCountry{{Code: "DE", Default: true}, {Code: "FR"}, {Code: "SE"}}
	if !slices.Equal(countries, want) {
		t.Fatalf("countries %+v, want %+v", countries, want)
	}
}

func TestBankCountriesReportsAnUnreachableCatalogue(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.Fail("/aspsps", ebfake.Fault{Status: http.StatusUnprocessableEntity, Body: upstreamSecret})

	countries, err := store.Query(context.Background(), f.caller, store.BankCountries, store.BankCountriesArgs{})

	if refused := refusalOf(t, err); refused.Reason != "BANK_REJECTED" {
		t.Fatalf("reason %s, want BANK_REJECTED", refused.Reason)
	}
	if len(countries) != 0 {
		t.Fatalf("failed lookup returned %d countries", len(countries))
	}
}

func TestAnonymousCallerCannotListBankCountries(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	_, err := store.Query(context.Background(), f.env.Anonymous(t), store.BankCountries, store.BankCountriesArgs{})

	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("anonymous bank countries error = %v, want FORBIDDEN", err)
	}
}

func TestCompleteConnectionOnCleanDatabaseStoresSessionAccountsAndQueuesSync(t *testing.T) {
	f := newConnectionFixture(t)

	f.mustConnect(t, callbackCode, bankSession("s1",
		bankAccount("a1", "fr761", "eur", "Main"),
		bankAccount("a2", "FR762", "EUR", "Savings"),
	))

	if statuses := f.sessionStatuses(t); len(statuses) != 1 || statuses["s1"] != store.SessionActive {
		t.Fatalf("sessions %v, want only s1 active", statuses)
	}
	accounts := f.accounts(t)
	main, savings := accounts["iban:FR761"], accounts["iban:FR762"]
	if len(accounts) != 2 || main.externalID != "a1" || main.currency != "EUR" || savings.externalID != "a2" || savings.name != "Savings" {
		t.Fatalf("accounts %+v", accounts)
	}
	if main.sessionID != savings.sessionID {
		t.Fatal("accounts of one bank session point at different sessions")
	}
	if triggers := f.syncRunTriggers(t); len(triggers) != 1 || triggers[0] != store.TriggerConnection {
		t.Fatalf("sync runs %v, want one connection run", triggers)
	}
	if states := f.pendingStates(t); len(states) != 0 {
		t.Fatalf("%d pending connections left after completion", len(states))
	}
}

func TestCompleteConnectionRefusesUnknownState(t *testing.T) {
	f := newConnectionFixture(t)

	err := f.complete("never-issued", callbackCode)

	if !errors.Is(err, store.ErrUnknownConnectionState) {
		t.Fatalf("error = %v, want ErrUnknownConnectionState", err)
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 0 {
		t.Fatalf("%d CreateSession calls for an unknown state", calls)
	}
}

func TestCompleteConnectionRefusesAnotherUserAndLeavesTheStateForItsStarter(t *testing.T) {
	f := newConnectionFixture(t)
	mallory := f.env.AddUser(t, "mallory", store.RoleMember)
	state := f.startConnection(t)
	f.env.Bank.AddSession(callbackCode, bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))

	err := f.completeAs(mallory.ID, state, callbackCode)

	if !errors.Is(err, store.ErrConnectionOfAnotherUser) {
		t.Fatalf("error = %v, want ErrConnectionOfAnotherUser", err)
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 0 {
		t.Fatalf("%d CreateSession calls for another user's state", calls)
	}
	if states := f.pendingStates(t); len(states) != 1 {
		t.Fatalf("%d pending connections after the refusal, want the starter's state kept", len(states))
	}
	if err := f.complete(state, callbackCode); err != nil {
		t.Fatalf("starter completing after the refusal: %v", err)
	}
}

func TestCompleteConnectionRefusesExpiredState(t *testing.T) {
	f := newConnectionFixture(t)
	state := f.startConnection(t)
	f.env.Bank.AddSession(callbackCode, bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))
	f.env.Clock.Advance(expiredBeyondTTL)

	err := f.complete(state, callbackCode)

	if !errors.Is(err, store.ErrUnknownConnectionState) {
		t.Fatalf("error = %v, want ErrUnknownConnectionState", err)
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 0 {
		t.Fatalf("%d CreateSession calls for an expired state", calls)
	}
	if statuses := f.sessionStatuses(t); len(statuses) != 0 {
		t.Fatalf("sessions %v stored for an expired state", statuses)
	}
}

func TestCallbackStateCannotBeReplayed(t *testing.T) {
	f := newConnectionFixture(t)
	state := f.startConnection(t)
	f.env.Bank.AddSession(callbackCode, bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))
	if err := f.complete(state, callbackCode); err != nil {
		t.Fatalf("first completion: %v", err)
	}

	err := f.complete(state, callbackCode)

	if !errors.Is(err, store.ErrUnknownConnectionState) {
		t.Fatalf("replay error = %v, want ErrUnknownConnectionState", err)
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 1 {
		t.Fatalf("%d CreateSession calls, want 1", calls)
	}
}

func TestConcurrentCallbacksWithOneStateCreateOneBankSession(t *testing.T) {
	f := newConnectionFixture(t)
	const iterations, racers = 20, 6
	for i := 0; i < iterations; i++ {
		code := fmt.Sprintf("code-%d", i)
		f.env.Bank.AddSession(code, bankSession(fmt.Sprintf("s-%d", i), bankAccount("a1", "FR761", "EUR", "Main")))
		state := f.startConnection(t)
		callsBefore := f.env.Bank.Calls(ebfake.CreateSession)
		outcomes := make([]error, racers)
		var wg sync.WaitGroup
		for j := range outcomes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				outcomes[j] = f.complete(state, code)
			}()
		}
		wg.Wait()
		succeeded := 0
		for _, err := range outcomes {
			if err == nil {
				succeeded++
			} else if !errors.Is(err, store.ErrUnknownConnectionState) {
				t.Fatalf("iteration %d: unexpected error %v", i, err)
			}
		}
		if calls := f.env.Bank.Calls(ebfake.CreateSession) - callsBefore; succeeded != 1 || calls != 1 {
			t.Fatalf("iteration %d: %d completions succeeded with %d CreateSession calls, want 1 and 1", i, succeeded, calls)
		}
	}
}

func TestCompleteConnectionBankFailureConsumesStateAndStoresNothing(t *testing.T) {
	f := newConnectionFixture(t)
	state := f.startConnection(t)
	f.env.Bank.Fail("/sessions", ebfake.Fault{Status: http.StatusInternalServerError, Body: upstreamSecret})

	err := f.complete(state, callbackCode)

	if err == nil || errors.Is(err, store.ErrUnknownConnectionState) {
		t.Fatalf("error = %v, want a bank failure", err)
	}
	if statuses := f.sessionStatuses(t); len(statuses) != 0 {
		t.Fatalf("sessions %v stored after a bank failure", statuses)
	}
	if triggers := f.syncRunTriggers(t); len(triggers) != 0 {
		t.Fatalf("sync runs %v queued after a bank failure", triggers)
	}
	if replay := f.complete(state, callbackCode); !errors.Is(replay, store.ErrUnknownConnectionState) {
		t.Fatalf("replay after failure = %v, want ErrUnknownConnectionState", replay)
	}
}

func TestCompleteConnectionRefusesSessionResponsesThatCannotBeStored(t *testing.T) {
	cases := map[string]enablebanking.SessionResponse{
		"no session id":           bankSession("", bankAccount("a1", "FR761", "EUR", "Main")),
		"account without id":      bankSession("s1", bankAccount("", "FR761", "EUR", "Main")),
		"no validity":             {SessionID: "s1", Accounts: []enablebanking.AccountResponse{bankAccount("a1", "FR761", "EUR", "Main")}},
		"colliding account names": bankSession("s1", bankAccount("a1", "", "EUR", "Main"), bankAccount("a2", "", "EUR", "Main")),
	}
	for name, session := range cases {
		t.Run(name, func(t *testing.T) {
			f := newConnectionFixture(t)

			if err := f.connect(t, callbackCode, session); err == nil {
				t.Fatal("unstorable session response was accepted")
			}
			if statuses := f.sessionStatuses(t); len(statuses) != 0 {
				t.Fatalf("sessions %v stored", statuses)
			}
			if accounts := f.accounts(t); len(accounts) != 0 {
				t.Fatalf("accounts %v stored", accounts)
			}
		})
	}
}

func TestCompleteConnectionKeysSharedIBANByCurrency(t *testing.T) {
	f := newConnectionFixture(t)

	f.mustConnect(t, callbackCode, bankSession("s1",
		bankAccount("a1", "FR761", "EUR", "Euro"),
		bankAccount("a2", "FR761", "USD", "Dollar"),
	))

	accounts := f.accounts(t)
	if len(accounts) != 2 || accounts["iban:FR761:EUR"].externalID != "a1" || accounts["iban:FR761:USD"].externalID != "a2" {
		t.Fatalf("accounts %+v, want one per currency of the shared IBAN", accounts)
	}
}

func TestCompleteConnectionRefusesSharedIBANWithoutCurrencies(t *testing.T) {
	f := newConnectionFixture(t)

	err := f.connect(t, callbackCode, bankSession("s1",
		bankAccount("a1", "FR761", "", "One"),
		bankAccount("a2", "FR761", "", "Two"),
	))

	if !errors.Is(err, store.ErrAccountKeysCollide) {
		t.Fatalf("error = %v, want ErrAccountKeysCollide", err)
	}
	if accounts := f.accounts(t); len(accounts) != 0 {
		t.Fatalf("accounts %v stored for colliding keys", accounts)
	}
}

func accountsByExternalID(accounts map[string]storedAccount) map[string]storedAccount {
	byExternal := make(map[string]storedAccount, len(accounts))
	for _, account := range accounts {
		byExternal[account.externalID] = account
	}
	return byExternal
}

func TestSameNamedAccountsWithoutIBANAtTwoBanksStayTwoAccountsAndBothSync(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "Amex", "code-amex", bankSession("s-amex", bankAccount("amex-1", "", "EUR", "Leo Morel")))
	f.mustConnectAt(t, "Revolut", "code-revolut", bankSession("s-revolut", bankAccount("revolut-1", "", "EUR", "Leo Morel")))

	accounts := accountsByExternalID(f.accounts(t))
	if len(accounts) != 2 || accounts["amex-1"].sessionID == accounts["revolut-1"].sessionID {
		t.Fatalf("accounts %+v, want one account per bank on its own session", accounts)
	}
	if statuses := f.sessionStatuses(t); statuses["s-amex"] != store.SessionActive || statuses["s-revolut"] != store.SessionActive {
		t.Fatalf("sessions %v, want both banks still active", statuses)
	}
	for _, uid := range []string{"amex-1", "revolut-1"} {
		f.env.Bank.SetTransactions(uid, ebfake.TransactionPage{Transactions: syncEntries(uid, 1)})
		f.env.Bank.SetBalances(uid, syncBalance("closingBooked", "1.00", "EUR"))
	}
	f.env.StartWorker(t)
	run, err := store.Mutate(context.Background(), f.caller, store.RequestSync, store.RequestSyncArgs{})
	if err != nil {
		t.Fatalf("request sync: %v", err)
	}
	runID, _ := golem.Value(run, store.SyncRuns.ID).Get()
	if done := awaitSyncRun(t, f.env, runID); done.status != store.SyncSucceeded || done.synced != 2 || done.ingested != 2 {
		t.Fatalf("sync ended %s synced=%d ingested=%d, want both accounts synced", done.status, done.synced, done.ingested)
	}
}

func TestReconnectingTheSameBankRelinksAnAccountWithoutIBAN(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "Amex", "code-1", bankSession("s1", bankAccount("amex-1", "", "EUR", "Leo Morel")))
	first := accountsByExternalID(f.accounts(t))["amex-1"]

	f.mustConnectAt(t, "Amex", "code-2", bankSession("s2", bankAccount("amex-9", "", "EUR", "Leo Morel")))

	accounts := accountsByExternalID(f.accounts(t))
	if len(accounts) != 1 || accounts["amex-9"].key != first.key || accounts["amex-9"].sessionID == first.sessionID {
		t.Fatalf("accounts %+v, want the one account relinked to the new session", accounts)
	}
}

func TestAnOldNameKeyIsUpgradedByItsOwnBankOnly(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "Amex", "code-1", bankSession("s1", bankAccount("amex-1", "", "EUR", "Leo Morel")))
	stored, _, err := f.env.System.Accounts.FindFirst(context.Background(), store.Accounts.Where(store.Accounts.UserID.Eq(f.user.ID)), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("find the account: %v", err)
	}
	accountID, _ := golem.Value(stored, store.Accounts.ID).Get()
	if _, err := f.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(accountID),
		store.Accounts.Update(store.Accounts.AccountKey.Set("name:Leo Morel:CACC"))); err != nil {
		t.Fatalf("store the old key format: %v", err)
	}

	f.mustConnectAt(t, "Revolut", "code-2", bankSession("s2", bankAccount("revolut-1", "", "EUR", "Leo Morel")))
	f.mustConnectAt(t, "Amex", "code-3", bankSession("s3", bankAccount("amex-2", "", "EUR", "Leo Morel")))

	accounts := accountsByExternalID(f.accounts(t))
	if len(accounts) != 2 || accounts["amex-2"].key == "name:Leo Morel:CACC" || accounts["revolut-1"].key == "name:Leo Morel:CACC" {
		t.Fatalf("accounts %+v, want the Amex account upgraded in place and the Revolut one kept apart", accounts)
	}
	if _, kept := accounts["amex-1"]; kept {
		t.Fatalf("accounts %+v still hold the Amex account under its old id", accounts)
	}
}

func TestAccountsWithoutIBANAreToldApartByTheirOtherIdentifier(t *testing.T) {
	f := newConnectionFixture(t)
	card := func(uid, other string) enablebanking.AccountResponse {
		account := bankAccount(uid, "", "EUR", "Leo Morel")
		account.AccountID.Other = &enablebanking.GenericIdentification{Identification: other, SchemeName: "BBAN"}
		return account
	}

	f.mustConnectAt(t, "Amex", "code-1", bankSession("s1", card("c1", "111"), card("c2", "222")))

	if accounts := f.accounts(t); len(accounts) != 2 {
		t.Fatalf("accounts %+v, want two cards told apart by their identifiers", accounts)
	}
}

func TestAFailedLocalSaveDeletesTheProviderSession(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))

	err := f.connect(t, "code-2", bankSession("s2", bankAccount("a1", "FR762", "EUR", "Moved")))

	if err == nil {
		t.Fatal("a session whose account cannot be stored was accepted")
	}
	deleted := f.env.Bank.Requests(ebfake.DeleteSession)
	if len(deleted) != 1 || deleted[0].Path != "/sessions/s2" {
		t.Fatalf("bank saw session deletions %+v, want s2 deleted", deleted)
	}
	if statuses := f.sessionStatuses(t); len(statuses) != 1 {
		t.Fatalf("sessions %v stored, want only the first", statuses)
	}
}

func TestAnUnstorableSessionResponseDeletesTheProviderSession(t *testing.T) {
	f := newConnectionFixture(t)

	err := f.connect(t, callbackCode, bankSession("s1", bankAccount("a1", "", "EUR", "Main"), bankAccount("a2", "", "EUR", "Main")))

	if !errors.Is(err, store.ErrAccountKeysCollide) {
		t.Fatalf("error = %v, want ErrAccountKeysCollide", err)
	}
	if deleted := f.env.Bank.Requests(ebfake.DeleteSession); len(deleted) != 1 || deleted[0].Path != "/sessions/s1" {
		t.Fatalf("bank saw session deletions %+v, want s1 deleted", deleted)
	}
}

func TestCompleteConnectionStoresEmptyCurrencyForUnusableCurrency(t *testing.T) {
	f := newConnectionFixture(t)

	f.mustConnect(t, callbackCode, bankSession("s1", bankAccount("a1", "FR761", "XXX", "Main")))

	if account := f.accounts(t)["iban:FR761"]; account.currency != "" {
		t.Fatalf("currency %q, want empty for XXX", account.currency)
	}
}

func TestReconnectingRepointsExistingAccountAndRefreshesItsDetails(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("s1", bankAccount("a1", "FR761", "EUR", "Old name")))
	first := f.accounts(t)["iban:FR761"]

	f.mustConnect(t, "code-2", bankSession("s2", bankAccount("a9", "FR761", "EUR", "New name")))

	accounts := f.accounts(t)
	refreshed := accounts["iban:FR761"]
	if len(accounts) != 1 || refreshed.externalID != "a9" || refreshed.name != "New name" {
		t.Fatalf("accounts %+v, want the one account refreshed", accounts)
	}
	if refreshed.sessionID == first.sessionID {
		t.Fatal("account still points at the old bank session")
	}
}

func TestReconnectingKeepsCurrencyWhenTheBankReportsAnUnusableOne(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))

	f.mustConnect(t, "code-2", bankSession("s2", bankAccount("a1", "FR761", "XXX", "Main")))
	if currency := f.accounts(t)["iban:FR761"].currency; currency != "EUR" {
		t.Fatalf("currency %q after an unusable one, want EUR kept", currency)
	}

	f.mustConnect(t, "code-3", bankSession("s3", bankAccount("a1", "FR761", "usd", "Main")))
	if currency := f.accounts(t)["iban:FR761"].currency; currency != "USD" {
		t.Fatalf("currency %q after a usable one, want USD", currency)
	}
}

func TestCompleteConnectionReplacesActiveSessionsLeftWithoutAccounts(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("emptied", bankAccount("a1", "FR761", "EUR", "Main")))
	f.mustConnect(t, "code-2", bankSession("untouched", bankAccount("a2", "FR762", "EUR", "Savings")))

	f.mustConnect(t, "code-3", bankSession("current", bankAccount("a1", "FR761", "EUR", "Main")))

	statuses := f.sessionStatuses(t)
	want := map[string]store.SessionStatus{"emptied": store.SessionReplaced, "untouched": store.SessionActive, "current": store.SessionActive}
	if len(statuses) != len(want) {
		t.Fatalf("sessions %v, want %v", statuses, want)
	}
	for id, status := range want {
		if statuses[id] != status {
			t.Fatalf("session %s is %q, want %q (all: %v)", id, statuses[id], status, statuses)
		}
	}
}

func TestCompleteConnectionLeavesOtherUsersSessionsAlone(t *testing.T) {
	f := newConnectionFixture(t)
	bob := f.env.AddUser(t, "bob", store.RoleMember)
	if _, err := f.env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(bob.ID),
		store.BankSessions.ExternalSessionID.Create("bobs"),
		store.BankSessions.AspspName.Create("Bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(f.env.Clock.Now().Add(bankValidity)),
	)); err != nil {
		t.Fatalf("create bob's session: %v", err)
	}

	f.mustConnect(t, callbackCode, bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))

	row, found, err := f.env.System.BankSessions.FindFirst(context.Background(),
		store.BankSessions.Where(store.BankSessions.UserID.Eq(bob.ID)),
		store.BankSessions.Select(store.BankSessions.Status),
	)
	if err != nil || !found {
		t.Fatalf("read bob's session: found=%v err=%v", found, err)
	}
	if status, _ := golem.Value(row, store.BankSessions.Status).Get(); status != store.SessionActive {
		t.Fatalf("bob's session is %q, want active", status)
	}
}

func TestConcurrentConnectionCompletionsKeepOneAccountPerKey(t *testing.T) {
	f := newConnectionFixture(t)
	const iterations = 20
	for i := 0; i < iterations; i++ {
		iban := fmt.Sprintf("FR76%04d", i)
		var states [2]string
		for j := range states {
			code := fmt.Sprintf("code-%d-%d", i, j)
			f.env.Bank.AddSession(code, bankSession(fmt.Sprintf("s-%d-%d", i, j), bankAccount("a-"+iban, iban, "EUR", "Main")))
			states[j] = f.startConnection(t)
		}
		failures := make([]error, len(states))
		var wg sync.WaitGroup
		for j := range states {
			wg.Add(1)
			go func() {
				defer wg.Done()
				failures[j] = f.complete(states[j], fmt.Sprintf("code-%d-%d", i, j))
			}()
		}
		wg.Wait()
		for j, err := range failures {
			if err != nil {
				t.Fatalf("iteration %d completion %d: %v", i, j, err)
			}
		}
	}
	if accounts := f.accounts(t); len(accounts) != iterations {
		t.Fatalf("%d accounts, want %d", len(accounts), iterations)
	}
}

func TestPurgeExpiredConnectionsRemovesOnlyExpiredStatesAcrossPages(t *testing.T) {
	f := newConnectionFixture(t)
	const expired = 501
	for i := 0; i < expired; i++ {
		f.recordPending(t, fmt.Sprintf("expired-%d", i), f.env.Clock.Now().Add(-time.Minute))
	}
	f.recordPending(t, "live", f.env.Clock.Now().Add(time.Minute))

	if err := store.PurgeExpiredConnections(context.Background(), f.env.System, f.env.Deps); err != nil {
		t.Fatalf("purge: %v", err)
	}

	if states := f.pendingStates(t); len(states) != 1 || states[0] != "live" {
		t.Fatalf("pending states after purge: %d, want only live", len(states))
	}
}

func (f connectionFixture) recordPending(t *testing.T, state string, expiresAt time.Time) {
	t.Helper()
	if _, err := f.env.System.PendingConnections.Create(context.Background(), store.PendingConnections.Create(
		store.PendingConnections.State.Create(state),
		store.PendingConnections.UserID.Create(f.user.ID),
		store.PendingConnections.AspspName.Create("Bank"),
		store.PendingConnections.AspspCountry.Create("FR"),
		store.PendingConnections.ExpiresAt.Create(expiresAt),
	)); err != nil {
		t.Fatalf("record pending connection %s: %v", state, err)
	}
}

func TestMemberConnectsABankWithTheAdminsCredential(t *testing.T) {
	f := newConnectionFixture(t)
	f.env.Bank.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	banks, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR"})
	if err != nil || len(banks) != 1 {
		t.Fatalf("member lists %d banks with error %v, want 1", len(banks), err)
	}
	f.mustConnect(t, callbackCode, bankSession("s1", bankAccount("a1", "fr761", "eur", "Main")))

	if statuses := f.sessionStatuses(t); statuses["s1"] != store.SessionActive {
		t.Fatalf("sessions %v, want s1 active for the member", statuses)
	}
}

func TestBanksSearchesNamesIgnoringCaseAndAccents(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Société Générale", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	banks, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR", Search: golem.InputValueOf("  SOCIETE ")})

	if err != nil {
		t.Fatalf("banks: %v", err)
	}
	if want := []store.Bank{{Name: "Société Générale", Country: "FR"}}; !slices.Equal(banks, want) {
		t.Fatalf("banks %+v, want %+v", banks, want)
	}
}

func (f connectionFixture) connectedIn(t *testing.T, countries ...string) {
	t.Helper()
	for i, country := range countries {
		if _, err := f.env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
			store.BankSessions.UserID.Create(f.user.ID), store.BankSessions.ExternalSessionID.Create(fmt.Sprintf("session-%d", i)),
			store.BankSessions.AspspName.Create("Bank"), store.BankSessions.AspspCountry.Create(country),
			store.BankSessions.ValidUntil.Create(f.env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID)); err != nil {
			t.Fatalf("create session: %v", err)
		}
	}
}

func TestBankCountriesDefaultToTheCountryWithTheMostConnections(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("DE", enablebanking.ASPSPEntry{Name: "N26", Country: "DE"})
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	f.env.BankCatalogue.SetASPSPs("SE", enablebanking.ASPSPEntry{Name: "Nordea", Country: "SE"})
	f.connectedIn(t, "SE", "FR", "FR", "GB")

	countries, err := store.Query(context.Background(), f.caller, store.BankCountries, store.BankCountriesArgs{})

	if err != nil {
		t.Fatalf("bank countries: %v", err)
	}
	if want := []store.BankCountry{{Code: "DE"}, {Code: "FR", Default: true}, {Code: "SE"}}; !slices.Equal(countries, want) {
		t.Fatalf("countries %+v, want %+v", countries, want)
	}
}

func TestBanksSearchesTheSameCountryWithoutAskingUpstreamAgain(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	for _, search := range []string{"", "q", "qon", "bours"} {
		if _, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR", Search: golem.InputValueOf(search)}); err != nil {
			t.Fatalf("banks %q: %v", search, err)
		}
	}

	if calls := f.env.BankCatalogue.Calls(ebfake.ListASPSPs); calls != 1 {
		t.Fatalf("catalogue calls = %d, want one per country while it is fresh", calls)
	}
}

func TestBanksAskUpstreamAgainOnceTheCountryListExpires(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	if _, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR"}); err != nil {
		t.Fatalf("banks: %v", err)
	}
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Shine", Country: "FR"})
	f.env.Clock.Advance(24 * time.Hour)

	banks, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR", Search: golem.InputValueOf("shine")})

	if err != nil || len(banks) != 1 || f.env.BankCatalogue.Calls(ebfake.ListASPSPs) != 2 {
		t.Fatalf("banks = %+v, %v after %d calls; want Shine from a second upstream call", banks, err, f.env.BankCatalogue.Calls(ebfake.ListASPSPs))
	}
}

func TestBanksRefusesAnOverLongSearchWithoutAskingUpstream(t *testing.T) {
	f := newConnectionFixtureWithStoreOptions(t, storetest.WithSeparateBankCatalogue())
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})

	_, err := store.Query(context.Background(), f.caller, store.Banks, store.BanksArgs{Country: "FR", Search: golem.InputValueOf(strings.Repeat("q", 81))})

	if refused := refusalOf(t, err); refused.Reason != "INVALID_SEARCH" {
		t.Fatalf("reason %s, want INVALID_SEARCH", refused.Reason)
	}
	if calls := f.env.BankCatalogue.Calls(ebfake.ListASPSPs); calls != 0 {
		t.Fatalf("catalogue calls = %d, want none for a refused search", calls)
	}
}

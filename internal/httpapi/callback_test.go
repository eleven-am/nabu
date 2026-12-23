package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	upstreamSecret = "UPSTREAM-SECRET-MARKER"
	bankCode       = "bank-auth-code"
)

func (f *fixture) startConnection(user storetest.TestUser) string {
	f.t.Helper()
	ctx := context.Background()
	f.env.ConfigureBanking(f.t)
	caller := f.env.Caller(f.t, user, store.ScopeReadWrite)
	f.env.Bank.AddSession(bankCode, enablebanking.SessionResponse{
		SessionID: "session-1",
		ASPSP:     enablebanking.ASPSP{Name: "Boursorama", Country: "FR"},
		Access:    enablebanking.SessionAccess{ValidUntil: f.env.Clock.Now().Add(90 * 24 * time.Hour)},
		Accounts: []enablebanking.AccountResponse{{
			UID:       "account-1",
			AccountID: enablebanking.AccountIdentifier{IBAN: "FR7630006000011234567890189"},
			Name:      "Current account", Currency: "EUR", CashAccountType: "CACC",
		}},
	})
	if _, err := store.Mutate(ctx, caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"}); err != nil {
		f.t.Fatalf("start bank connection: %v", err)
	}
	requests := f.env.Bank.Requests(ebfake.StartAuth)
	var started struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(requests[len(requests)-1].Body, &started); err != nil || started.State == "" {
		f.t.Fatalf("read connection state from the bank request: %v", err)
	}
	return started.State
}

func callbackPath(state, code string) string {
	return "/v1/auth/callback?" + url.Values{"state": {state}, "code": {code}}.Encode()
}

func (f *fixture) completeConnection(authorization, state, code string) *httptest.ResponseRecorder {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"state": state, "code": code})
	if err != nil {
		f.t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/callback", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", f.env.Deps.Endpoints.Origin)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	return recorder
}

func (f *fixture) bankSessionsOf(user storetest.TestUser) int {
	f.t.Helper()
	count, err := f.env.System.BankSessions.Count(context.Background(), store.BankSessions.Where(store.BankSessions.UserID.Eq(user.ID)))
	if err != nil {
		f.t.Fatalf("count bank sessions: %v", err)
	}
	return int(count)
}

func TestTheBankRedirectSendsTheBrowserToTheAppPageThatFinishesTheConnection(t *testing.T) {
	f := newFixture(t)

	response := f.get(callbackPath("state-1", "code&1") + "&iss=ignored")

	if response.Code != http.StatusSeeOther {
		t.Fatalf("status %d, want a 303 to the app page", response.Code)
	}
	location, err := url.Parse(response.Header().Get("Location"))
	if err != nil || location.Path != "/bank-callback" || location.Query().Get("state") != "state-1" || location.Query().Get("code") != "code&1" || location.Query().Has("iss") {
		t.Fatalf("location %q, want /bank-callback carrying only state and code", response.Header().Get("Location"))
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestTheUserWhoStartedTheConnectionFinishesIt(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)

	response := f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status %d body %s, want 204", response.Code, bodyOf(t, response))
	}
	if sessions := f.bankSessionsOf(alice); sessions != 1 {
		t.Fatalf("alice has %d bank sessions, want the connected one", sessions)
	}
}

func TestAnotherSignedInUserCannotFinishTheConnectionAndLeavesItForTheStarter(t *testing.T) {
	f := newFixture(t)
	mallory := f.env.AddUser(t, "mallory", store.RoleMember)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(mallory)

	refused := f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode)

	if refused.Code != http.StatusForbidden {
		t.Fatalf("status %d body %s, want 403", refused.Code, bodyOf(t, refused))
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 0 {
		t.Fatalf("bank session created %d times for the wrong user, want none", calls)
	}
	if sessions := f.bankSessionsOf(alice) + f.bankSessionsOf(mallory); sessions != 0 {
		t.Fatalf("%d bank sessions stored after a refusal, want none", sessions)
	}
	if finished := f.completeConnection(bearer(f.jwtFor(mallory)), state, bankCode); finished.Code != http.StatusNoContent {
		t.Fatalf("starter status %d, want the refusal to leave the state unclaimed", finished.Code)
	}
}

func TestFinishingTheConnectionNeedsASignedInSession(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)

	anonymous := f.completeConnection("", state, bankCode)

	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("status %d body %s, want 401", anonymous.Code, bodyOf(t, anonymous))
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 0 {
		t.Fatalf("bank session created %d times without a session, want none", calls)
	}
	if finished := f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode); finished.Code != http.StatusNoContent {
		t.Fatalf("status after signing in %d, want the state still pending", finished.Code)
	}
}

func TestFinishingTheConnectionRefusesAForeignOrigin(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/callback", strings.NewReader(`{"state":"`+state+`","code":"`+bankCode+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://evil.test")
	request.Header.Set("Authorization", bearer(f.jwtFor(alice)))
	recorder := httptest.NewRecorder()

	f.handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden || f.env.Bank.Calls(ebfake.CreateSession) != 0 {
		t.Fatalf("status %d, want 403 before touching the bank", recorder.Code)
	}
}

func TestTheConnectionStateCannotBeReplayed(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)
	f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode)

	replay := f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode)

	if replay.Code != http.StatusBadRequest || !strings.Contains(bodyOf(t, replay), "CONNECTION_STATE_UNKNOWN") {
		t.Fatalf("replay status %d body %s, want 400 CONNECTION_STATE_UNKNOWN", replay.Code, bodyOf(t, replay))
	}
	if calls := f.env.Bank.Calls(ebfake.CreateSession); calls != 1 {
		t.Fatalf("bank session created %d times, want exactly 1", calls)
	}
}

func TestFinishingTheConnectionWithoutStateOrCodeIsRefused(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	for _, pair := range [][2]string{{"state", ""}, {"", "code"}} {
		response := f.completeConnection(bearer(f.jwtFor(alice)), pair[0], pair[1])

		if response.Code != http.StatusBadRequest {
			t.Fatalf("%v: status %d, want 400", pair, response.Code)
		}
	}
}

func TestAFailedConnectionHidesItsCause(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)
	f.env.Bank.Fail("/sessions", ebfake.Fault{Status: http.StatusInternalServerError, Body: upstreamSecret})

	response := f.completeConnection(bearer(f.jwtFor(alice)), state, bankCode)

	body := bodyOf(t, response)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d body %s, want 500", response.Code, body)
	}
	for _, cause := range []string{upstreamSecret, "create bank session", "status 500"} {
		if strings.Contains(body, cause) {
			t.Fatalf("failure body leaks %q from the failure cause: %s", cause, body)
		}
	}
	if !strings.Contains(f.logs.String(), "create bank session") {
		t.Fatalf("log %q lacks the cause that the reply hides", f.logs.String())
	}
}

func TestAbandonedBankConnectionFreesTheUserToStartAgain(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	state := f.startConnection(alice)

	abandoned := f.completeConnection(bearer(f.jwtFor(alice)), state, "")

	if abandoned.Code != http.StatusBadRequest || !strings.Contains(bodyOf(t, abandoned), "CALLBACK_INCOMPLETE") {
		t.Fatalf("abandoned callback status %d body %s, want 400 CALLBACK_INCOMPLETE", abandoned.Code, bodyOf(t, abandoned))
	}
	_, err := store.Mutate(t.Context(), f.env.Caller(t, alice, store.ScopeReadWrite), store.StartBankConnection, store.StartBankConnectionArgs{AspspName: "Boursorama", Country: "FR"})
	if err != nil {
		t.Fatalf("starting again after abandoning the bank: %v", err)
	}
}

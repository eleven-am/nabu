package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const novemberPeriod = "?from=2026-11-01&to=2026-11-30"

type documentBook struct {
	f       *fixture
	owner   storetest.TestUser
	account golem.UUID
	event   golem.UUID
	tab     golem.UUID
}

func newDocumentBook(t *testing.T, f *fixture, username string) *documentBook {
	t.Helper()
	ctx := context.Background()
	owner := f.env.AddUser(t, username, store.RoleMember)
	session, err := f.env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("documents-"+username),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(f.env.Clock.Now().Add(90*24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := f.env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("current"),
		store.Accounts.ExternalID.Create(username+"-current"), store.Accounts.IBAN.Create("FR76 0000"), store.Accounts.Name.Create("Leo Morel"),
		store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	book := &documentBook{f: f, owner: owner}
	book.account, _ = golem.Value(account, store.Accounts.ID).Get()
	book.event = book.purchase(t)
	tab, err := store.Mutate(ctx, f.env.Caller(t, owner, store.ScopeReadWrite), store.CreateTab, store.CreateTabArgs{Name: "London & Paris"})
	if err != nil {
		t.Fatalf("create tab: %v", err)
	}
	book.tab = tab.ID
	if _, err := store.Mutate(ctx, f.env.Caller(t, owner, store.ScopeReadWrite), store.AddToTab, store.TabEventsArgs{TabID: tab.ID, EventIDs: []golem.UUID{book.event}}); err != nil {
		t.Fatalf("add to tab: %v", err)
	}
	return book
}

func (b *documentBook) purchase(t *testing.T) golem.UUID {
	t.Helper()
	ctx := context.Background()
	line := enablebanking.TransactionEntry{
		EntryReference: "EDF-1", Status: "BOOK", BookingDate: "2026-11-03",
		TransactionAmount:    enablebanking.Amount{Amount: "148.00", Currency: "EUR"},
		CreditDebitIndicator: "DBIT", RemittanceInfo: enablebanking.FlexString("PRLV SEPA EDF"),
		Creditor: &enablebanking.Party{Name: "EDF"},
	}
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
	fetch := store.RecordFetch{Records: []banking.MappedRecord{record}, ObservedAt: b.f.env.Clock.Now()}
	if _, err := store.IngestRecords(ctx, b.f.env.System, b.owner.ID, b.account, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	if _, err := store.RegroupLedger(ctx, b.f.env.System, b.owner.ID); err != nil {
		t.Fatalf("regroup: %v", err)
	}
	row, found, err := b.f.env.System.Events.FindFirst(ctx, store.Events.Where(store.Events.UserID.Eq(b.owner.ID)), store.Events.Select(store.Events.ID))
	if err != nil || !found {
		t.Fatalf("find event: found=%t err=%v", found, err)
	}
	id, _ := golem.Value(row, store.Events.ID).Get()
	return id
}

func (b *documentBook) paths() map[string]string {
	return map[string]string{
		"all accounts": httpapi.AllAccountsStatementPath + novemberPeriod,
		"account":      httpapi.AccountStatementPath(b.account) + novemberPeriod,
		"receipt":      httpapi.ReceiptPath(b.event),
		"tab":          httpapi.TabDocumentPath(b.tab),
	}
}

func requirePDF(t *testing.T, name string, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("%s: status %d: %s", name, response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/pdf" {
		t.Errorf("%s: content type %q", name, got)
	}
	if !bytes.HasPrefix(response.Body.Bytes(), []byte("%PDF")) {
		t.Errorf("%s: body is not a PDF", name)
	}
}

func TestEachDocumentDownloadsAsANamedPDFForItsOwner(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")
	filenames := map[string]string{
		"all accounts": "nabu-statement-all-accounts-2026-11.pdf",
		"account":      "nabu-statement-boursorama-2026-11.pdf",
		"receipt":      "nabu-receipt-edf-2026-11-03-148-00-" + alice.event.String()[:4] + ".pdf",
		"tab":          "nabu-tab-london-paris.pdf",
	}

	for name, path := range alice.paths() {
		response := f.getWithBearer(path, alice.owner, nil)
		requirePDF(t, name, response)
		if got, want := response.Header().Get("Content-Disposition"), `attachment; filename="`+filenames[name]+`"`; got != want {
			t.Errorf("%s: content disposition %q, want %q", name, got, want)
		}
	}
}

func TestAnotherUsersDocumentIsNotFound(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")
	bob := newDocumentBook(t, f, "bob")

	for name, path := range alice.paths() {
		if name == "all accounts" {
			continue
		}
		if response := f.getWithBearer(path, bob.owner, nil); response.Code != http.StatusNotFound {
			t.Errorf("bob reading alice's %s: status %d, want 404", name, response.Code)
		}
	}
	for _, path := range []string{"/v1/accounts/not-an-id/statement.pdf" + novemberPeriod, "/v1/transactions/not-an-id/receipt.pdf", "/v1/tabs/" + alice.tab.String() + ".png"} {
		if response := f.getWithBearer(path, alice.owner, nil); response.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, response.Code)
		}
	}
}

func TestAStatementRefusesAMissingMalformedOrBackwardsPeriod(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")

	for _, base := range []string{httpapi.AllAccountsStatementPath, httpapi.AccountStatementPath(alice.account)} {
		for _, period := range []string{"", "?from=2026-11-01", "?from=01/11/2026&to=2026-11-30", "?from=2026-11-30&to=2026-11-01"} {
			if response := f.getWithBearer(base+period, alice.owner, nil); response.Code != http.StatusBadRequest {
				t.Errorf("%s%s: status %d, want 400", base, period, response.Code)
			}
		}
	}
}

func TestDocumentsNeedTheSameSignInAsGraphQL(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")
	key, _ := f.apiKeyFor(alice.owner, store.ScopeRead)
	cookie := f.sessionCookieFor(alice.owner)
	withCookie := map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}

	cases := map[string]struct {
		headers map[string]string
		status  int
	}{
		"anonymous":             {nil, http.StatusUnauthorized},
		"garbage":               {map[string]string{"Authorization": bearer("not-a-token")}, http.StatusUnauthorized},
		"read api key":          {map[string]string{"Authorization": bearer(key)}, http.StatusOK},
		"session download":      {merge(withCookie, map[string]string{"Sec-Fetch-Site": "same-origin"}), http.StatusOK},
		"cross-site cookie":     {merge(withCookie, map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusForbidden},
		"cookie without origin": {withCookie, http.StatusForbidden},
	}
	for document, path := range alice.paths() {
		for name, tc := range cases {
			if response := f.send(http.MethodGet, path, tc.headers, ""); response.Code != tc.status {
				t.Errorf("%s with %s: status %d, want %d", document, name, response.Code, tc.status)
			}
		}
	}
}

func merge(maps ...map[string]string) map[string]string {
	merged := map[string]string{}
	for _, values := range maps {
		for name, value := range values {
			merged[name] = value
		}
	}
	return merged
}

func TestADocumentOutlivesTheServerWideWriteTimeout(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")
	server := httptest.NewUnstartedServer(f.handler)
	server.Config.WriteTimeout = time.Nanosecond
	server.Start()
	t.Cleanup(server.Close)
	request, err := http.NewRequest(http.MethodGet, server.URL+httpapi.AllAccountsStatementPath+novemberPeriod, nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Authorization", bearer(f.jwtFor(alice.owner)))

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("document cut off by the write timeout: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("status %d err %v, want the whole PDF", response.StatusCode, err)
	}
}

func TestAnEmptyTabOrABookWithoutAccountsHasNothingToPrint(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")
	empty, err := store.Mutate(context.Background(), f.env.Caller(t, alice.owner, store.ScopeReadWrite), store.CreateTab, store.CreateTabArgs{Name: "Someday"})
	if err != nil {
		t.Fatalf("create tab: %v", err)
	}
	newcomer := f.env.AddUser(t, "carol", store.RoleMember)

	if response := f.getWithBearer(httpapi.TabDocumentPath(empty.ID), alice.owner, nil); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "no transactions to print") {
		t.Errorf("empty tab: status %d %q, want 400 saying there is nothing to print", response.Code, response.Body.String())
	}
	if response := f.getWithBearer(httpapi.AllAccountsStatementPath+novemberPeriod, newcomer, nil); response.Code != http.StatusBadRequest {
		t.Errorf("statement without accounts: status %d, want 400", response.Code)
	}
}

func TestTheSpreadsheetExportIsGone(t *testing.T) {
	f := newFixture(t)
	alice := newDocumentBook(t, f, "alice")

	if response := f.getWithBearer("/v1/transactions.csv", alice.owner, nil); response.Code != http.StatusNotFound {
		t.Errorf("the old export answered %d, want 404", response.Code)
	}
}

package enablebanking_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

func TestStartAuth(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetAuthURL("https://bank.example.com/auth")

	resp, err := client.StartAuth(context.Background(), enablebanking.AuthRequest{
		ASPSP: enablebanking.ASPSP{Name: "Test Bank", Country: "FR"},
		State: "state123",
	})

	require.NoError(t, err)
	assert.Equal(t, "https://bank.example.com/auth", resp.URL)
	requests := fake.Requests(ebfake.StartAuth)
	require.Len(t, requests, 1)
	assert.Contains(t, string(requests[0].Body), `"state":"state123"`)
}

func TestCreateSession(t *testing.T) {
	client, fake := newFakeClient(t)
	validUntil := time.Date(2026, 6, 3, 12, 40, 28, 0, time.UTC)
	fake.AddSession("auth-code-123", enablebanking.SessionResponse{
		SessionID: "sess_abc",
		ASPSP:     enablebanking.ASPSP{Name: "Test Bank", Country: "FR"},
		Access:    enablebanking.SessionAccess{ValidUntil: validUntil},
		PSUType:   "personal",
		Accounts: []enablebanking.AccountResponse{{
			UID:             "6a4dc8f0-b64f-4801-bb02-e5d24ede9d27",
			AccountID:       enablebanking.AccountIdentifier{IBAN: "FR7630006000011234567890189"},
			Name:            "Current Account",
			Currency:        "EUR",
			CashAccountType: "CACC",
		}},
	})

	resp, err := client.CreateSession(context.Background(), "auth-code-123")

	require.NoError(t, err)
	assert.Equal(t, "sess_abc", resp.SessionID)
	assert.Equal(t, "Test Bank", resp.ASPSP.Name)
	assert.True(t, validUntil.Equal(resp.Access.ValidUntil))
	require.Len(t, resp.Accounts, 1)
	assert.Equal(t, "FR7630006000011234567890189", resp.Accounts[0].AccountID.IBAN)
	assert.Equal(t, "CACC", resp.Accounts[0].CashAccountType)
}

func TestCreateSession_UnknownCode(t *testing.T) {
	client, _ := newFakeClient(t)

	_, err := client.CreateSession(context.Background(), "nope")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Status)
}

func TestDeleteSession(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.AddSession("code", enablebanking.SessionResponse{SessionID: "s/1"})

	require.NoError(t, client.DeleteSession(context.Background(), "s/1"))

	requests := fake.Requests(ebfake.DeleteSession)
	require.Len(t, requests, 1)
	assert.Equal(t, "/sessions/s/1", requests[0].Path)
	var apiErr *enablebanking.APIError
	require.ErrorAs(t, client.DeleteSession(context.Background(), "s/1"), &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Status)
}

func TestGetAccounts(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.AddSession("code", enablebanking.SessionResponse{
		SessionID: "sess_abc",
		Accounts:  []enablebanking.AccountResponse{{UID: "acc1", AccountID: enablebanking.AccountIdentifier{IBAN: "FR1234"}}},
	})

	accounts, err := client.GetAccounts(context.Background(), "sess_abc")

	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.Equal(t, "acc1", accounts[0].UID)
	assert.Equal(t, "FR1234", accounts[0].AccountID.IBAN)
}

func TestGetAccounts_EscapesSessionID(t *testing.T) {
	var escapedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escapedPath = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"accounts":[]}`)
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).GetAccounts(context.Background(), "a/b?c")

	require.NoError(t, err)
	assert.Equal(t, "/sessions/a%2Fb%3Fc/accounts", escapedPath)
}

func TestGetTransactions_FollowsContinuationKeys(t *testing.T) {
	client, fake := newFakeClient(t)
	specialKey := "a+b/c=d&e f"
	fake.SetTransactions("acc1",
		ebfake.TransactionPage{
			Transactions:    []enablebanking.TransactionEntry{{TransactionID: "tx1"}},
			ContinuationKey: specialKey,
		},
		ebfake.TransactionPage{
			Transactions: []enablebanking.TransactionEntry{{TransactionID: "tx2"}},
		},
	)

	entries, err := client.GetTransactions(context.Background(), "acc1", "2026-01-01")

	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, "tx1", entries[0].TransactionID)
	assert.Equal(t, "tx2", entries[1].TransactionID)
	requests := fake.Requests(ebfake.GetTransactions)
	require.Len(t, requests, 2)
	assert.Equal(t, specialKey, requests[1].Query.Get("continuation_key"))
	assert.Equal(t, "2026-01-01", requests[1].Query.Get("date_from"))
}

func TestGetTransactions_StopsOnRepeatedContinuationKey(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetTransactions("acc1",
		ebfake.TransactionPage{ContinuationKey: "same"},
		ebfake.TransactionPage{ContinuationKey: "same"},
	)

	entries, err := client.GetTransactions(context.Background(), "acc1", "2026-01-01")

	require.ErrorIs(t, err, enablebanking.ErrRepeatedContinuationKey)
	assert.Nil(t, entries)
	assert.Equal(t, 2, fake.Calls(ebfake.GetTransactions))
}

func TestGetTransactions_StopsAtPageLimit(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1)
		_, _ = fmt.Fprintf(w, `{"transactions":[],"continuation_key":"page-%d"}`, n)
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).GetTransactions(context.Background(), "acc1", "2026-01-01")

	require.ErrorIs(t, err, enablebanking.ErrTooManyTransactionPages)
	assert.EqualValues(t, 1000, calls.Load())
}

func TestGetTransactions_PageErrorIsReturned(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetTransactions("acc1", ebfake.TransactionPage{})
	fake.Fail("/accounts/acc1/transactions", ebfake.Fault{Status: http.StatusBadRequest})

	_, err := client.GetTransactions(context.Background(), "acc1", "2026-01-01")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Status)
}

func TestGetBalances(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetBalances("acc1", enablebanking.BalanceEntry{
		BalanceAmount: enablebanking.Amount{Amount: "1500.00", Currency: "EUR"},
		BalanceType:   "closingBooked",
	})

	resp, err := client.GetBalances(context.Background(), "acc1")

	require.NoError(t, err)
	require.Len(t, resp.Balances, 1)
	assert.Equal(t, "1500.00", resp.Balances[0].BalanceAmount.Amount)
	assert.Equal(t, "closingBooked", resp.Balances[0].BalanceType)
}

func TestListASPSPs(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR",
		enablebanking.ASPSPEntry{Name: "BNP Paribas", Country: "FR", BIC: "BNPAFRPP", PSUTypes: []string{"personal"}},
		enablebanking.ASPSPEntry{Name: "Crédit Agricole", Country: "FR", Logo: "https://example.com/ca.png", Beta: true, PSUTypes: []string{"personal", "business"}},
	)

	aspsps, err := client.ListASPSPs(context.Background(), "FR")

	require.NoError(t, err)
	require.Len(t, aspsps, 2)
	assert.Equal(t, "BNPAFRPP", aspsps[0].BIC)
	assert.False(t, aspsps[0].Beta)
	assert.Equal(t, "Crédit Agricole", aspsps[1].Name)
	assert.True(t, aspsps[1].Beta)
	assert.Equal(t, []string{"personal", "business"}, aspsps[1].PSUTypes)
}

func TestListASPSPs_Empty(t *testing.T) {
	client, _ := newFakeClient(t)

	aspsps, err := client.ListASPSPs(context.Background(), "XX")

	require.NoError(t, err)
	assert.Empty(t, aspsps)
}

func TestListASPSPs_EscapesCountry(t *testing.T) {
	var rawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"aspsps":[]}`)
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).ListASPSPs(context.Background(), "F&R=1")

	require.NoError(t, err)
	assert.Equal(t, "country=F%26R%3D1", rawQuery)
}

func TestListASPSPs_AllCountriesSendsNoCountry(t *testing.T) {
	var rawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"aspsps":[{"name":"N26","country":"DE"},{"name":"Qonto","country":"FR"}]}`)
	}))
	t.Cleanup(server.Close)

	aspsps, err := newClientFor(t, server.URL).ListASPSPs(context.Background(), "")

	require.NoError(t, err)
	assert.Empty(t, rawQuery)
	assert.Len(t, aspsps, 2)
}

func TestFakeListsEveryCountryWhenNoneIsGiven(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	fake.SetASPSPs("DE", enablebanking.ASPSPEntry{Name: "N26", Country: "DE"})

	aspsps, err := client.ListASPSPs(context.Background(), "")

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Qonto", "N26"}, []string{aspsps[0].Name, aspsps[1].Name})
}

func TestAPIErrorClassification(t *testing.T) {
	tests := []struct {
		name          string
		fault         ebfake.Fault
		retryable     bool
		accessDenied  bool
		rateLimited   bool
		bankLimit     bool
		psuIncomplete bool
		periodRefused bool
		code          string
		retryAfter    time.Duration
	}{
		{name: "bad request", fault: ebfake.Fault{Status: http.StatusBadRequest}},
		{
			name:      "bank side error",
			fault:     ebfake.Fault{Status: http.StatusBadRequest, Body: `{"code":400,"message":"Error interacting with ASPSP","error":"ASPSP_ERROR"}`},
			retryable: true,
			code:      "ASPSP_ERROR",
		},
		{
			name:      "bank timeout",
			fault:     ebfake.Fault{Status: http.StatusBadRequest, Body: `{"error":"ASPSP_TIMEOUT"}`},
			retryable: true,
			code:      "ASPSP_TIMEOUT",
		},
		{
			name:          "transactions period refused",
			fault:         ebfake.Fault{Status: http.StatusUnprocessableEntity, Body: `{"code":422,"error":"WRONG_TRANSACTIONS_PERIOD"}`},
			periodRefused: true,
			code:          "WRONG_TRANSACTIONS_PERIOD",
		},
		{
			name:          "date interval refused",
			fault:         ebfake.Fault{Status: http.StatusBadRequest, Body: `{"error":"WRONG_DATE_INTERVAL"}`},
			periodRefused: true,
			code:          "WRONG_DATE_INTERVAL",
		},
		{name: "other bad request", fault: ebfake.Fault{Status: http.StatusBadRequest, Body: `{"error":"WRONG_REQUEST_PARAMETERS"}`}, code: "WRONG_REQUEST_PARAMETERS"},
		{name: "unauthorized", fault: ebfake.Fault{Status: http.StatusUnauthorized}, accessDenied: true},
		{name: "forbidden", fault: ebfake.Fault{Status: http.StatusForbidden}, accessDenied: true},
		{
			name:        "rate limited with retry after",
			fault:       ebfake.Fault{Status: http.StatusTooManyRequests, RetryAfter: 42 * time.Second},
			rateLimited: true,
			retryAfter:  42 * time.Second,
		},
		{
			name:        "bank daily limit with retry after",
			fault:       ebfake.Fault{Status: http.StatusTooManyRequests, RetryAfter: time.Hour, Body: `{"code":429,"error":"ASPSP_RATE_LIMIT_EXCEEDED"}`},
			rateLimited: true,
			bankLimit:   true,
			code:        "ASPSP_RATE_LIMIT_EXCEEDED",
			retryAfter:  time.Hour,
		},
		{
			name:        "bank daily limit asking for more than an hour",
			fault:       ebfake.Fault{Status: http.StatusTooManyRequests, RetryAfter: 21600 * time.Second, Body: `{"code":429,"error":"ASPSP_RATE_LIMIT_EXCEEDED"}`},
			rateLimited: true,
			bankLimit:   true,
			code:        "ASPSP_RATE_LIMIT_EXCEEDED",
			retryAfter:  6 * time.Hour,
		},
		{
			name:        "rate limited asking for more than an hour",
			fault:       ebfake.Fault{Status: http.StatusTooManyRequests, RetryAfter: 21600 * time.Second},
			rateLimited: true,
			retryAfter:  time.Hour,
		},
		{
			name:          "incomplete user headers",
			fault:         ebfake.Fault{Status: http.StatusUnprocessableEntity, Body: `{"code":422,"error":"PSU_HEADER_NOT_PROVIDED"}`},
			psuIncomplete: true,
			code:          "PSU_HEADER_NOT_PROVIDED",
		},
		{name: "server error", fault: ebfake.Fault{Status: http.StatusInternalServerError}, retryable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, fake := newFakeClient(t)
			fake.Fail("/accounts/acc1/balances", tt.fault)

			_, err := client.GetBalances(context.Background(), "acc1")

			var apiErr *enablebanking.APIError
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, tt.fault.Status, apiErr.Status)
			assert.Equal(t, tt.retryable, apiErr.Retryable())
			assert.Equal(t, tt.accessDenied, apiErr.AccessDenied())
			assert.Equal(t, tt.rateLimited, apiErr.RateLimited())
			assert.Equal(t, tt.bankLimit, apiErr.BankLimitReached())
			assert.Equal(t, tt.psuIncomplete, apiErr.PSUHeadersIncomplete())
			assert.Equal(t, tt.periodRefused, apiErr.PeriodRefused())
			assert.Equal(t, tt.code, apiErr.Code)
			assert.Equal(t, tt.retryAfter, apiErr.RetryAfter)
		})
	}
}

func TestAPIError_ErrorOmitsBody(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.Fail("/accounts/acc1/balances", ebfake.Fault{Status: http.StatusForbidden, Body: "secret-upstream-detail"})

	_, err := client.GetBalances(context.Background(), "acc1")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.NotContains(t, err.Error(), "secret-upstream-detail")
	assert.Contains(t, err.Error(), "403")
	assert.Equal(t, "secret-upstream-detail", apiErr.Body())
}

func TestAPIError_BodyIsBounded(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.Fail("/accounts/acc1/balances", ebfake.Fault{Status: http.StatusBadGateway, Body: strings.Repeat("x", 10_000)})

	_, err := client.GetBalances(context.Background(), "acc1")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Len(t, apiErr.Body(), 4096)
}

func TestAPIError_RetryAfterHTTPDate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", time.Now().Add(90*time.Second).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).GetBalances(context.Background(), "acc1")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Greater(t, apiErr.RetryAfter, 60*time.Second)
	assert.LessOrEqual(t, apiErr.RetryAfter, 90*time.Second)
}

func TestAPIError_UnparseableRetryAfterIsZero(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "soon")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).GetBalances(context.Background(), "acc1")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Zero(t, apiErr.RetryAfter)
}

func TestNetworkErrorIsNotAPIError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	baseURL := server.URL
	server.Close()

	_, err := newClientFor(t, baseURL).GetBalances(context.Background(), "acc1")

	require.Error(t, err)
	var apiErr *enablebanking.APIError
	assert.False(t, errors.As(err, &apiErr))
	assert.Contains(t, err.Error(), "request failed")
}

func TestInvalidJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "not-json")
	}))
	t.Cleanup(server.Close)

	_, err := newClientFor(t, server.URL).StartAuth(context.Background(), enablebanking.AuthRequest{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode response")
}

func TestCancelledContextStopsCall(t *testing.T) {
	client, fake := newFakeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := client.GetBalances(ctx, "acc1")

	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, fake.Calls(ebfake.GetBalances))
}

var errCloseFailed = errors.New("close failed")

type closeFailingBody struct{ io.Reader }

func (closeFailingBody) Close() error { return errCloseFailed }

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResponseBodyCloseErrorIsReported(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       closeFailingBody{strings.NewReader(`{"balances":[]}`)},
			Request:    r,
		}, nil
	})}
	client, err := enablebanking.NewClient(
		enablebanking.Config{BaseURL: "http://eb.test", HTTPClient: httpClient},
		testAppID,
		generateKey(t),
	)
	require.NoError(t, err)

	_, err = client.GetBalances(context.Background(), "acc1")

	require.ErrorIs(t, err, errCloseFailed)
}

func TestResponseBodyCloseErrorKeepsAPIError(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Header:     http.Header{},
			Body:       closeFailingBody{strings.NewReader("denied")},
			Request:    r,
		}, nil
	})}
	client, err := enablebanking.NewClient(
		enablebanking.Config{BaseURL: "http://eb.test", HTTPClient: httpClient},
		testAppID,
		generateKey(t),
	)
	require.NoError(t, err)

	_, err = client.GetBalances(context.Background(), "acc1")

	var apiErr *enablebanking.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.True(t, apiErr.AccessDenied())
	require.ErrorIs(t, err, errCloseFailed)
}

func TestNewClient_RequiresBaseURL(t *testing.T) {
	client, err := enablebanking.NewClient(enablebanking.Config{}, testAppID, generateKey(t))

	require.ErrorIs(t, err, enablebanking.ErrBaseURLRequired)
	assert.Nil(t, client)
}

func TestAPIError_RetryAfterIsBounded(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   time.Duration
	}{
		{name: "overflowing seconds are capped", header: "99999999999", want: time.Hour},
		{name: "just above the cap is capped", header: "3601", want: time.Hour},
		{name: "at the cap is kept", header: "3600", want: time.Hour},
		{name: "ordinary seconds are kept", header: "42", want: 42 * time.Second},
		{name: "negative is absent", header: "-5", want: 0},
		{name: "zero is absent", header: "0", want: 0},
		{name: "beyond int64 is absent", header: "99999999999999999999", want: 0},
		{name: "past date is absent", header: time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat), want: 0},
		{name: "far future date is capped", header: time.Now().Add(240 * time.Hour).UTC().Format(http.TimeFormat), want: time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", tt.header)
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			t.Cleanup(server.Close)

			_, err := newClientFor(t, server.URL).GetBalances(context.Background(), "acc1")

			var apiErr *enablebanking.APIError
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, tt.want, apiErr.RetryAfter)
		})
	}
}

func TestStartAuthDoesNotReplayPostOnRedirect(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		if r.URL.Path == "/auth" {
			http.Redirect(w, r, "/again", http.StatusTemporaryRedirect)
			return
		}
		_, _ = io.WriteString(w, `{"url":"https://bank.example.test/authorization"}`)
	}))
	t.Cleanup(server.Close)
	_, err := newClientFor(t, server.URL).StartAuth(t.Context(), enablebanking.AuthRequest{})
	require.Error(t, err)
	require.EqualValues(t, 1, posts.Load())
}

func TestStartAuthRejectsMissingOrUnsafeAuthorizationURL(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"url":"javascript:alert(1)"}`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
			t.Cleanup(server.Close)
			_, err := newClientFor(t, server.URL).StartAuth(t.Context(), enablebanking.AuthRequest{})
			require.Error(t, err)
		})
	}
}

package enablebanking

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	defaultHTTPTimeout  = 30 * time.Second
	maxTransactionPages = 1000
)

var (
	ErrBaseURLRequired         = errors.New("enable banking base URL is required")
	ErrRepeatedContinuationKey = errors.New("transactions continuation key repeated")
	ErrTooManyTransactionPages = errors.New("transactions exceeded page limit")
)

type Config struct {
	BaseURL    string
	HTTPClient *http.Client
}

type Client struct {
	httpClient *http.Client
	baseURL    string
	signer     tokenSigner
	psuHeaders PSUHeaders
}

func NewClient(config Config, appID string, key *rsa.PrivateKey) (*Client, error) {
	if config.BaseURL == "" {
		return nil, ErrBaseURLRequired
	}
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{
		httpClient: config.HTTPClient,
		baseURL:    config.BaseURL,
		signer:     tokenSigner{key: key, appID: appID},
	}, nil
}

func (c *Client) StartAuth(ctx context.Context, req AuthRequest) (*AuthResponse, error) {
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	singleAttempt := *c
	singleAttempt.httpClient = &client
	var resp AuthResponse
	if err := singleAttempt.do(ctx, http.MethodPost, "/auth", nil, req, &resp); err != nil {
		return nil, err
	}
	address, err := url.Parse(resp.URL)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil {
		return nil, errors.New("bank authorization response did not contain a valid HTTPS address")
	}
	return &resp, nil
}

func (c *Client) CreateSession(ctx context.Context, code string) (*SessionResponse, error) {
	var resp SessionResponse
	if err := c.do(ctx, http.MethodPost, "/sessions", nil, SessionRequest{Code: code}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) DeleteSession(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodDelete, "/sessions/"+url.PathEscape(sessionID), nil, nil, nil)
}

func (c *Client) GetAccounts(ctx context.Context, sessionID string) ([]AccountResponse, error) {
	var resp struct {
		Accounts []AccountResponse `json:"accounts"`
	}
	path := "/sessions/" + url.PathEscape(sessionID) + "/accounts"
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Accounts, nil
}

func (c *Client) getTransactionsPage(ctx context.Context, accountID, dateFrom, continuationKey string) (*TransactionsResponse, error) {
	query := url.Values{"date_from": {dateFrom}}
	if continuationKey != "" {
		query.Set("continuation_key", continuationKey)
	}
	var resp TransactionsResponse
	path := "/accounts/" + url.PathEscape(accountID) + "/transactions"
	if err := c.do(ctx, http.MethodGet, path, query, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) GetTransactions(ctx context.Context, accountID, dateFrom string) ([]TransactionEntry, error) {
	var entries []TransactionEntry
	seenKeys := make(map[string]struct{})
	continuationKey := ""
	for range maxTransactionPages {
		page, err := c.getTransactionsPage(ctx, accountID, dateFrom, continuationKey)
		if err != nil {
			return nil, err
		}
		entries = append(entries, page.Transactions...)
		if page.Continuation == "" {
			return entries, nil
		}
		if _, seen := seenKeys[page.Continuation]; seen {
			return nil, ErrRepeatedContinuationKey
		}
		seenKeys[page.Continuation] = struct{}{}
		continuationKey = page.Continuation
	}
	return nil, ErrTooManyTransactionPages
}

func (c *Client) GetBalances(ctx context.Context, accountID string) (*BalancesResponse, error) {
	var resp BalancesResponse
	path := "/accounts/" + url.PathEscape(accountID) + "/balances"
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) ListASPSPs(ctx context.Context, country string) ([]ASPSPEntry, error) {
	var resp ListASPSPsResponse
	query := url.Values{}
	if country != "" {
		query.Set("country", country)
	}
	if err := c.do(ctx, http.MethodGet, "/aspsps", query, nil, &resp); err != nil {
		return nil, err
	}
	return resp.ASPSPs, nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, result any) (err error) {
	req, err := c.newRequest(ctx, method, path, query, body)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close response body: %w", closeErr))
		}
	}()

	if resp.StatusCode >= http.StatusMultipleChoices {
		errorBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		if readErr != nil {
			return fmt.Errorf("read error response: %w", readErr)
		}
		return newAPIError(resp.StatusCode, resp.Header, errorBody, time.Now())
	}

	if result == nil {
		return nil
	}
	if err = json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *Client) newRequest(ctx context.Context, method, path string, query url.Values, body any) (*http.Request, error) {
	token, err := c.signer.sign(time.Now())
	if err != nil {
		return nil, fmt.Errorf("sign JWT: %w", err)
	}

	var bodyReader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(payload)
	}

	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	for name, value := range c.psuHeaders {
		req.Header.Set(name, value)
	}
	return req, nil
}

package descriptorapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

// DefaultBaseURL is the production address of DescriptorAPI. BatchSize is the most
// descriptors Enrich submits in one request.
const (
	DefaultBaseURL   = "https://api.descriptorapi.com"
	BatchSize        = 100
	monthlyMatchCap  = 500
	maxResponseBytes = 2 << 20

	requestsPerSecond = 2
	requestTimeout    = 90 * time.Second
)

// Lookup is one descriptor to identify, with the country of the transaction when known.
type Lookup struct {
	Descriptor string `json:"descriptor"`
	Country    string `json:"country,omitempty"`
}

// Merchant is the business DescriptorAPI matched a descriptor to.
type Merchant struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Website     string `json:"website"`
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	MCC         string `json:"mcc"`
}

// Result is the answer for one Lookup: the normalized descriptor, the matched Merchant
// (nil when none matched), the payment processor and kind of transaction, and the
// match confidence. Error is set when this item failed. A zero Result stands for an
// item whose answer did not correspond to its Lookup.
type Result struct {
	Descriptor string     `json:"descriptor"`
	Normalized string     `json:"normalized"`
	Merchant   *Merchant  `json:"merchant"`
	Processor  string     `json:"processor"`
	Kind       string     `json:"kind"`
	Confidence float64    `json:"confidence"`
	Verified   bool       `json:"verified"`
	Error      *ItemError `json:"error"`
}

// ItemError describes why DescriptorAPI could not process one item of a batch.
type ItemError struct {
	Code string `json:"code"`
}

// Batch is the outcome of Enrich. Submitted counts the lookups sent, which may be fewer
// than requested. Results holds one entry per submitted lookup, in order, and is empty
// when the batch failed.
type Batch struct {
	Submitted int
	Results   []Result
}

// HTTPError reports a response from DescriptorAPI with a status other than 200 OK.
type HTTPError struct {
	Method string
	Path   string
	Status int
}

// Error reports the method, path and status of the response.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("DescriptorAPI %s %s returned HTTP %d", e.Method, e.Path, e.Status)
}

// Config sets how a Client reaches DescriptorAPI: its base URL, the timeout of each
// request, and the rate limiter shared by its calls. Zero Timeout and nil Limiter
// select the defaults.
type Config struct {
	BaseURL string
	Timeout time.Duration
	Limiter *rate.Limiter
}

// DefaultConfig returns the production Config: the public base URL, a 90-second
// timeout, and a limit of two requests per second.
func DefaultConfig() Config {
	return Config{BaseURL: DefaultBaseURL, Timeout: requestTimeout, Limiter: rate.NewLimiter(requestsPerSecond, 1)}
}

// Client calls DescriptorAPI with one API key, waiting on its rate limiter before
// each request. It is safe for concurrent use.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
	limit   *rate.Limiter
}

// New returns a Client authenticating with key. It returns nil when key is blank, so
// a nil Client means DescriptorAPI is not configured. Redirects are not followed.
func New(config Config, key string) *Client {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	timeout := config.Timeout
	if timeout == 0 {
		timeout = requestTimeout
	}
	client := &Client{baseURL: config.BaseURL, key: key, limit: config.Limiter, http: &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
	if client.limit == nil {
		client.limit = rate.NewLimiter(requestsPerSecond, 1)
	}
	return client
}

type usageResponse struct {
	Usage struct {
		Billable  *int `json:"billable"`
		Remaining *int `json:"remaining"`
	} `json:"usage"`
}

// Enrich identifies the merchants behind lookups. It first reads the remaining
// monthly allowance and submits no more lookups than that, nor more than BatchSize;
// the caller resubmits the rest. It returns an empty Batch without error when lookups
// is empty, the allowance is used up, or DescriptorAPI answers 402 Payment Required.
//
// A request refused with a 3xx or 4xx status (redirects are not followed) returns an
// empty Batch and the error. Any other failure after the request was sent returns a
// Batch with Submitted set and no results, so the caller knows the lookups may have
// been billed. A result whose descriptor does not match its lookup is replaced by a
// zero Result, except that an item error with a blank descriptor is kept.
func (c *Client) Enrich(ctx context.Context, lookups []Lookup) (Batch, error) {
	if len(lookups) == 0 {
		return Batch{}, nil
	}
	remaining, err := c.Remaining(ctx)
	if err != nil || remaining == 0 {
		return Batch{}, err
	}
	lookups = lookups[:min(len(lookups), remaining, BatchSize)]
	batch := struct {
		Items []Lookup `json:"items"`
	}{Items: lookups}
	payload, err := json.Marshal(batch)
	if err != nil {
		return Batch{}, errors.New("could not encode DescriptorAPI batch")
	}
	var response struct {
		Results []Result `json:"results"`
	}
	status, err := c.request(ctx, http.MethodPost, "/v1/enrich/batch", payload, &response)
	if status == http.StatusPaymentRequired {
		return Batch{}, nil
	}
	submitted := Batch{Submitted: len(lookups)}
	if err != nil {
		if status >= 300 && status < 500 {
			return Batch{}, err
		}
		return submitted, err
	}
	if len(response.Results) != len(lookups) {
		return submitted, errors.New("DescriptorAPI returned an incomplete batch")
	}
	for i, result := range response.Results {
		if result.Descriptor != lookups[i].Descriptor && (result.Descriptor != "" || result.Error == nil) {
			response.Results[i] = Result{}
		}
	}
	submitted.Results = response.Results
	return submitted, nil
}

// Remaining returns how many lookups the account may still submit this month: the
// lesser of the plan's monthly cap less billed usage and the allowance DescriptorAPI
// reports. It fails when the usage call fails or reports an invalid figure.
func (c *Client) Remaining(ctx context.Context) (int, error) {
	var response usageResponse
	if _, err := c.request(ctx, http.MethodGet, "/v1/usage", nil, &response); err != nil {
		return 0, err
	}
	if response.Usage.Billable == nil || *response.Usage.Billable < 0 {
		return 0, errors.New("DescriptorAPI returned invalid usage")
	}
	remaining := monthlyMatchCap - *response.Usage.Billable
	if response.Usage.Remaining != nil {
		remaining = min(remaining, *response.Usage.Remaining)
	}
	return max(remaining, 0), nil
}

func (c *Client) request(ctx context.Context, method, path string, body []byte, output any) (int, error) {
	if err := c.limit.Wait(ctx); err != nil {
		return http.StatusRequestTimeout, err
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return http.StatusBadRequest, errors.New("could not create DescriptorAPI request")
	}
	request.Header.Set("Authorization", "Bearer "+c.key)
	if len(body) != 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("DescriptorAPI request failed")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, &HTTPError{Method: method, Path: path, Status: response.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes || json.Unmarshal(data, output) != nil {
		return response.StatusCode, errors.New("DescriptorAPI returned an invalid response")
	}
	return response.StatusCode, nil
}

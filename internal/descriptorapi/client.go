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

const (
	DefaultBaseURL   = "https://api.descriptorapi.com"
	BatchSize        = 100
	monthlyMatchCap  = 500
	maxResponseBytes = 2 << 20

	requestsPerSecond = 2
	requestTimeout    = 90 * time.Second
)

type Lookup struct {
	Descriptor string `json:"descriptor"`
	Country    string `json:"country,omitempty"`
}

type Merchant struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Website     string `json:"website"`
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	MCC         string `json:"mcc"`
}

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

type ItemError struct {
	Code string `json:"code"`
}

type Batch struct {
	Submitted int
	Results   []Result
}

type HTTPError struct {
	Method string
	Path   string
	Status int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("DescriptorAPI %s %s returned HTTP %d", e.Method, e.Path, e.Status)
}

type Config struct {
	BaseURL string
	Timeout time.Duration
	Limiter *rate.Limiter
}

func DefaultConfig() Config {
	return Config{BaseURL: DefaultBaseURL, Timeout: requestTimeout, Limiter: rate.NewLimiter(requestsPerSecond, 1)}
}

type Client struct {
	baseURL string
	key     string
	http    *http.Client
	limit   *rate.Limiter
}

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

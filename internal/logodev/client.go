package logodev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
)

const (
	DefaultBaseURL = "https://api.logo.dev"

	defaultHTTPTimeout   = 20 * time.Second
	defaultRetryAfter    = 30 * time.Second
	maxJSONBytes         = 1 << 20
	maxImageBytes        = 512 << 10
	expiredDownloadRetry = time.Minute
	searchResultLimit    = "5"
	imageSizePixels      = "64"
	imageFormat          = "png"
	logoReadyStatus      = "ready"
	retryAfterHeader     = "Retry-After"
	searchOperation      = "search"
	logoOperation        = "logo"
	downloadOperation    = "download"
)

var (
	ErrKeyRequired = errors.New("logo.dev API key is required")
	ErrURLRequired = errors.New("logo.dev base URL is required")
	ErrNoLogo      = errors.New("logo.dev has no usable logo")

	errMissingETag      = errors.New("logo.dev logo response has no etag")
	errResponseTooLarge = errors.New("logo.dev response is larger than allowed")
)

var rasterTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

type Config struct {
	BaseURL    string
	HTTPClient *http.Client
}

func DefaultConfig() Config {
	return Config{BaseURL: DefaultBaseURL}
}

type Brand struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

type Revision struct {
	URL  string
	ETag string
}

type Image struct {
	Bytes       []byte
	ContentType string
}

type APIError struct {
	Operation string
	Status    int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("logo.dev %s returned status %d", e.Operation, e.Status)
}

func (e *APIError) KeyRejected() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

func (e *APIError) Retryable() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= http.StatusInternalServerError
}

type NotReadyError struct {
	RetryAfter time.Duration
}

func (e *NotReadyError) Error() string {
	return fmt.Sprintf("logo.dev is still indexing the brand; retry in %s", e.RetryAfter)
}

type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewClient(config Config, apiKey string) (*Client, error) {
	if apiKey == "" {
		return nil, ErrKeyRequired
	}
	if config.BaseURL == "" {
		return nil, ErrURLRequired
	}
	return &Client{
		baseURL:    strings.TrimRight(config.BaseURL, "/"),
		apiKey:     apiKey,
		httpClient: httpsOnlyClient(config.HTTPClient),
	}, nil
}

var sharedPublicClient = sync.OnceValue(func() *http.Client {
	return &http.Client{Timeout: defaultHTTPTimeout, Transport: netaddr.PublicOnlyTransport(defaultHTTPTimeout)}
})

func httpsOnlyClient(configured *http.Client) *http.Client {
	if configured == nil {
		configured = sharedPublicClient()
	}
	client := *configured
	client.Transport = netaddr.HTTPSOnly(client.Transport)
	return &client
}

type searchResponse struct {
	Data []Brand `json:"data"`
}

type logoResponse struct {
	Data struct {
		Status string `json:"status"`
		URL    string `json:"url"`
		ETag   string `json:"etag"`
	} `json:"data"`
}

func (c *Client) Search(ctx context.Context, name string) ([]Brand, error) {
	query := url.Values{"q": {name}, "limit": {searchResultLimit}}
	body, _, err := c.callAPI(ctx, searchOperation, "/v2/search", query)
	if err != nil {
		return nil, err
	}
	var response searchResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode logo.dev search response: %w", err)
	}
	return response.Data, nil
}

func (c *Client) Lookup(ctx context.Context, domain string) (Revision, error) {
	query := url.Values{"domain": {domain}, "size": {imageSizePixels}, "format": {imageFormat}}
	body, header, err := c.callAPI(ctx, logoOperation, "/v2/brands/logo", query)
	if err != nil {
		return Revision{}, noLogoOn(err, http.StatusNotFound)
	}
	var response logoResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return Revision{}, fmt.Errorf("decode logo.dev logo response: %w", err)
	}
	if response.Data.Status != logoReadyStatus || response.Data.URL == "" {
		return Revision{}, &NotReadyError{RetryAfter: retryDelay(header)}
	}
	if response.Data.ETag == "" {
		return Revision{}, errMissingETag
	}
	return Revision{URL: response.Data.URL, ETag: response.Data.ETag}, nil
}

func (c *Client) Download(ctx context.Context, revision Revision) (Image, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, revision.URL, nil)
	if err != nil {
		return Image{}, err
	}
	body, header, err := c.fetch(request, downloadOperation, maxImageBytes)
	var failure *APIError
	if errors.As(err, &failure) && failure.KeyRejected() {
		return Image{}, &NotReadyError{RetryAfter: expiredDownloadRetry}
	}
	if errors.Is(err, netaddr.ErrNotHTTPS) {
		return Image{}, ErrNoLogo
	}
	if err != nil {
		return Image{}, noLogoOn(err, http.StatusNotFound)
	}
	mediaType, _, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil || !rasterTypes[mediaType] || len(body) == 0 {
		return Image{}, ErrNoLogo
	}
	return Image{Bytes: body, ContentType: mediaType}, nil
}

func (c *Client) callAPI(ctx context.Context, operation, path string, query url.Values) ([]byte, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	return c.fetch(request, operation, maxJSONBytes)
}

func (c *Client) fetch(request *http.Request, operation string, limit int64) ([]byte, http.Header, error) {
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, nil, transportFailure(operation, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusAccepted {
		return nil, nil, &NotReadyError{RetryAfter: retryDelay(response.Header)}
	}
	if response.StatusCode != http.StatusOK {
		return nil, nil, &APIError{Operation: operation, Status: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, nil, transportFailure(operation, err)
	}
	if int64(len(body)) > limit {
		return nil, nil, errResponseTooLarge
	}
	return body, response.Header, nil
}

func noLogoOn(err error, status int) error {
	var apiErr *APIError
	if (errors.As(err, &apiErr) && apiErr.Status == status) || errors.Is(err, errResponseTooLarge) {
		return ErrNoLogo
	}
	return err
}

func retryDelay(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get(retryAfterHeader))
	if err != nil || seconds <= 0 {
		return defaultRetryAfter
	}
	return time.Duration(seconds) * time.Second
}

func transportFailure(operation string, err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return fmt.Errorf("logo.dev %s request failed: %w", operation, err)
}

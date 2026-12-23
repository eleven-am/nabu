package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// DefaultBaseURL is the production address of the Pushover API.
const (
	DefaultBaseURL     = "https://api.pushover.net"
	messagesPath       = "/1/messages.json"
	maxErrorBodyBytes  = 4 << 10
	firstClientError   = 400
	firstServerError   = 500
	firstSuccessStatus = 200
	firstRedirect      = 300
)

// Pushover sends push notices to one Pushover account, identified by its user key and application token.
type Pushover struct {
	baseURL    string
	httpClient *http.Client
	userKey    string
	apiToken   string
}

// NewPushover returns a Pushover that posts to the API at baseURL using httpClient,
// for the account userKey and the application apiToken.
func NewPushover(baseURL string, httpClient *http.Client, userKey, apiToken string) *Pushover {
	return &Pushover{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: httpClient,
		userKey:    userKey,
		apiToken:   apiToken,
	}
}

// Send delivers a notice with the given title and message. It returns nil on a 2xx
// response. Otherwise it returns a *DeliveryError carrying the status and the start of
// the response body, or the transport failure when no response arrived.
func (p *Pushover) Send(ctx context.Context, title, message string) (err error) {
	form := url.Values{
		"token":   {p.apiToken},
		"user":    {p.userKey},
		"title":   {title},
		"message": {message},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+messagesPath, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("build pushover request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return &DeliveryError{Cause: err}
	}
	defer func() {
		closeErr := resp.Body.Close()
		if closeErr == nil {
			return
		}
		closeErr = fmt.Errorf("close pushover response body: %w", closeErr)
		if err == nil {
			err = &DeliveryError{Status: resp.StatusCode, Cause: closeErr}
			return
		}
		err = errors.Join(err, closeErr)
	}()

	if resp.StatusCode >= firstSuccessStatus && resp.StatusCode < firstRedirect {
		return nil
	}

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	return &DeliveryError{Status: resp.StatusCode, Body: body, Cause: readErr}
}

// DeliveryError reports a Pushover notice that was not cleanly delivered. Status is the
// HTTP status, or zero when no response arrived; Body is the start of an error
// response; Cause is the underlying failure.
type DeliveryError struct {
	Status int
	Body   []byte
	Cause  error
}

// Permanent reports whether retrying the same notice cannot succeed: the API refused
// it with a client error other than 429 Too Many Requests.
func (e *DeliveryError) Permanent() bool {
	return e.Status >= firstClientError && e.Status < firstServerError && e.Status != http.StatusTooManyRequests
}

// Delivered reports whether the API accepted the notice, which happens when the
// failure was only in closing the response, so a retry would send the notice twice.
func (e *DeliveryError) Delivered() bool {
	return e.Status >= firstSuccessStatus && e.Status < firstRedirect
}

func (e *DeliveryError) Error() string {
	if e.Delivered() {
		return fmt.Sprintf("pushover notice delivered but the response could not be closed: %v", e.Cause)
	}
	if e.Status == 0 {
		return fmt.Sprintf("pushover request failed: %v", e.Cause)
	}
	return fmt.Sprintf("pushover rejected request: status %d", e.Status)
}

func (e *DeliveryError) Unwrap() error {
	return e.Cause
}

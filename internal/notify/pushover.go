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

const (
	DefaultBaseURL     = "https://api.pushover.net"
	messagesPath       = "/1/messages.json"
	maxErrorBodyBytes  = 4 << 10
	firstClientError   = 400
	firstServerError   = 500
	firstSuccessStatus = 200
	firstRedirect      = 300
)

type Pushover struct {
	baseURL    string
	httpClient *http.Client
	userKey    string
	apiToken   string
}

func NewPushover(baseURL string, httpClient *http.Client, userKey, apiToken string) *Pushover {
	return &Pushover{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: httpClient,
		userKey:    userKey,
		apiToken:   apiToken,
	}
}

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

type DeliveryError struct {
	Status int
	Body   []byte
	Cause  error
}

func (e *DeliveryError) Permanent() bool {
	return e.Status >= firstClientError && e.Status < firstServerError && e.Status != http.StatusTooManyRequests
}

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

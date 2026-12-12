package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Pushover {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewPushover(server.URL, server.Client(), "user-key", "api-token")
}

func asDeliveryError(t *testing.T, err error) *DeliveryError {
	t.Helper()
	var delivery *DeliveryError
	if !errors.As(err, &delivery) {
		t.Fatalf("expected *DeliveryError, got %T: %v", err, err)
	}
	return delivery
}

func TestSendPostsFormFields(t *testing.T) {
	var gotPath, gotType string
	var gotForm url.Values
	client := newTestClient(t, func(_ http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotType = r.Header.Get("Content-Type")
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotForm = r.PostForm
	})

	if err := client.Send(context.Background(), "Session expired", "Reconnect your bank"); err != nil {
		t.Fatalf("send: %v", err)
	}

	if gotPath != "/1/messages.json" {
		t.Errorf("path = %q", gotPath)
	}
	if gotType != "application/x-www-form-urlencoded" {
		t.Errorf("content type = %q", gotType)
	}
	want := map[string]string{"token": "api-token", "user": "user-key", "title": "Session expired", "message": "Reconnect your bank"}
	for field, value := range want {
		if gotForm.Get(field) != value {
			t.Errorf("form %s = %q, want %q", field, gotForm.Get(field), value)
		}
	}
}

func TestSendClientErrorIsPermanent(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"errors":["application token is invalid"]}`, http.StatusBadRequest)
	})

	delivery := asDeliveryError(t, client.Send(context.Background(), "t", "m"))

	if delivery.Status != http.StatusBadRequest || !delivery.Permanent() {
		t.Errorf("status %d permanent %v", delivery.Status, delivery.Permanent())
	}
	if !strings.Contains(string(delivery.Body), "application token is invalid") {
		t.Errorf("body = %q", delivery.Body)
	}
}

func TestSendServerErrorIsRetryable(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})

	delivery := asDeliveryError(t, client.Send(context.Background(), "t", "m"))

	if delivery.Status != http.StatusBadGateway || delivery.Permanent() {
		t.Errorf("status %d permanent %v", delivery.Status, delivery.Permanent())
	}
}

func TestSendNetworkErrorIsRetryable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	client := NewPushover(server.URL, server.Client(), "u", "t")
	server.Close()

	delivery := asDeliveryError(t, client.Send(context.Background(), "t", "m"))

	if delivery.Status != 0 || delivery.Permanent() || delivery.Cause == nil {
		t.Errorf("status %d permanent %v cause %v", delivery.Status, delivery.Permanent(), delivery.Cause)
	}
}

func TestSendBoundsErrorBodyAndKeepsItOutOfMessage(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(strings.Repeat("x", 3*maxErrorBodyBytes) + "secret-tail"))
	})

	delivery := asDeliveryError(t, client.Send(context.Background(), "t", "m"))

	if len(delivery.Body) != maxErrorBodyBytes {
		t.Errorf("body length = %d, want %d", len(delivery.Body), maxErrorBodyBytes)
	}
	if delivery.Error() != "pushover rejected request: status 400" {
		t.Errorf("error = %q", delivery.Error())
	}
}

func TestSendHonoursContextCancellation(t *testing.T) {
	release := make(chan struct{})
	client := newTestClient(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := client.Send(ctx, "t", "m")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	if asDeliveryError(t, err).Permanent() {
		t.Error("cancellation must not be permanent")
	}
}

func TestSendRateLimitIsRetryable(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})

	delivery := asDeliveryError(t, client.Send(context.Background(), "t", "m"))

	if delivery.Status != http.StatusTooManyRequests || delivery.Permanent() {
		t.Errorf("status %d permanent %v", delivery.Status, delivery.Permanent())
	}
}

type closeFailingBody struct{}

func (closeFailingBody) Read([]byte) (int, error) { return 0, io.EOF }
func (closeFailingBody) Close() error             { return errors.New("close failed") }

func clientReplying(status int) *Pushover {
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: closeFailingBody{}, Header: http.Header{}}, nil
	})
	return NewPushover("http://pushover.test", &http.Client{Transport: transport}, "user-key", "api-token")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestSendCloseFailureAfterSuccessReportsDelivered(t *testing.T) {
	err := clientReplying(http.StatusOK).Send(context.Background(), "t", "m")

	delivery := asDeliveryError(t, err)
	if !delivery.Delivered() || delivery.Permanent() {
		t.Fatalf("delivered = %v permanent = %v, want a delivered notice that is not a failure", delivery.Delivered(), delivery.Permanent())
	}
}

func TestSendCloseFailureAfterRejectionStaysUndelivered(t *testing.T) {
	err := clientReplying(http.StatusInternalServerError).Send(context.Background(), "t", "m")

	if delivery := asDeliveryError(t, err); delivery.Delivered() {
		t.Fatal("a 500 response with a close failure was reported as delivered")
	}
}

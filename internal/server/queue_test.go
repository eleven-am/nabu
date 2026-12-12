package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	deliveryTimeout = 10 * time.Second
	settleTime      = 500 * time.Millisecond
	noticeAttempts  = 3
)

type pushoverStub struct {
	requests atomic.Int32
	status   int
}

func (s *pushoverStub) client() *http.Client {
	return &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		s.requests.Add(1)
		return &http.Response{StatusCode: s.status, Body: io.NopCloser(http.NoBody), Header: http.Header{}}, nil
	})}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (r roundTripper) RoundTrip(request *http.Request) (*http.Response, error) { return r(request) }

type failingCloser struct{}

func (failingCloser) Read([]byte) (int, error) { return 0, io.EOF }
func (failingCloser) Close() error             { return errors.New("close failed") }

func runNoticeWorker(t *testing.T, pushover *notify.Pushover) (*store.App[store.Principal], jobTypes, *servertest.LogBuffer) {
	t.Helper()
	logs := &servertest.LogBuffer{}
	log := newLogger(logs)
	process := &process{log: log}
	jobs := jobTypes{registry: queue.NewRegistry()}
	var err error
	if err = process.registerSyncJobs(&jobs); err != nil {
		t.Fatalf("register sync jobs: %v", err)
	}
	if err = process.registerBackgroundJobs(&jobs); err != nil {
		t.Fatalf("register background jobs: %v", err)
	}
	definition := notifyDefinition(pushover, log)
	definition.MaxAttempts = noticeAttempts
	definition.Backoff = queue.Backoff{Base: 10 * time.Millisecond, Cap: 20 * time.Millisecond}
	if jobs.notify, err = queue.Register(jobs.registry, definition); err != nil {
		t.Fatalf("register notify job: %v", err)
	}
	app := openApp(t, jobs, log)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = app.RunQueueWorker(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
	return app, jobs, logs
}

func enqueueNotice(t *testing.T, app *store.App[store.Principal], jobs jobTypes) {
	t.Helper()
	pending, err := jobs.notify.New(store.NotifyPayload{Title: "Session expired", Message: "Reconnect your bank"})
	if err != nil {
		t.Fatalf("build notice job: %v", err)
	}
	err = app.System().Transaction(context.Background(), func(tx *store.SystemTx[store.Principal]) error {
		_, err := tx.Enqueue(context.Background(), pending)
		return err
	})
	if err != nil {
		t.Fatalf("enqueue notice: %v", err)
	}
}

func TestNotifyServerErrorIsRetriedAndDeadLetterLogged(t *testing.T) {
	stub := &pushoverStub{status: http.StatusInternalServerError}
	app, jobs, logs := runNoticeWorker(t, notify.NewPushover("http://pushover.test", stub.client(), "user", "token"))

	enqueueNotice(t, app, jobs)

	logs.WaitFor(t, notifyDeadLetterMessage, deliveryTimeout)
	if got := stub.requests.Load(); got != noticeAttempts {
		t.Fatalf("pushover requests = %d, want %d attempts before the dead letter", got, noticeAttempts)
	}
	if logs.Count(`"title":"Session expired"`) != 1 {
		t.Fatalf("dead letter log lacks the notice title: %s", logs.String())
	}
}

func TestNotifyClientErrorIsNotRetried(t *testing.T) {
	stub := &pushoverStub{status: http.StatusBadRequest}
	app, jobs, logs := runNoticeWorker(t, notify.NewPushover("http://pushover.test", stub.client(), "user", "token"))

	enqueueNotice(t, app, jobs)

	logs.WaitFor(t, notifyDeadLetterMessage, deliveryTimeout)
	time.Sleep(settleTime)
	if got := stub.requests.Load(); got != 1 {
		t.Fatalf("pushover requests = %d, want 1 because a rejected token will not succeed on retry", got)
	}
}

func TestNotifyDeliveredWithFailingBodyCloseIsNotResent(t *testing.T) {
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Body: failingCloser{}, Header: http.Header{}}, nil
	})}
	app, jobs, logs := runNoticeWorker(t, notify.NewPushover("http://pushover.test", client, "user", "token"))

	enqueueNotice(t, app, jobs)

	deadline := time.Now().Add(deliveryTimeout)
	for requests.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(settleTime)
	if got := requests.Load(); got != 1 {
		t.Fatalf("pushover requests = %d, want 1 so a delivered notice is never duplicated", got)
	}
	logs.WaitFor(t, notifyDeliveredWithWarning, deliveryTimeout)
	if logs.Count(notifyDeadLetterMessage) != 0 {
		t.Fatalf("a delivered notice was dead-lettered: %s", logs.String())
	}
}

func TestNotifyDeliveredNoticeLeavesNoDeadLetter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	app, jobs, logs := runNoticeWorker(t, notify.NewPushover(server.URL, server.Client(), "user", "token"))

	enqueueNotice(t, app, jobs)

	time.Sleep(settleTime)
	if logs.Count(notifyDeadLetterMessage) != 0 {
		t.Fatalf("a delivered notice was dead-lettered: %s", logs.String())
	}
}

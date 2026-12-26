package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	liveSyncRunsQuery  = `subscription { syncRunEvents { eventID version type id entity { id trigger status requestedAt startedAt finishedAt accountsSynced accountsFailed transactionsIngested entriesSkipped errorCode _version __typename } } }`
	liveAttentionQuery = `subscription { attentionChanges }`
	liveHistoryQuery   = `subscription { syncHistoryChanges }`
	liveMessageWait    = 5 * time.Second
)

type liveMessage struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type liveFailure struct {
	Extensions struct {
		Code   string `json:"code"`
		Reason string `json:"reason"`
	} `json:"extensions"`
}

type liveSyncRunPayload struct {
	Data struct {
		SyncRunEvents struct {
			Entity struct {
				Status string `json:"status"`
			} `json:"entity"`
		} `json:"syncRunEvents"`
	} `json:"data"`
}

type liveSubscription struct {
	t       *testing.T
	conn    *websocket.Conn
	status  string
	pending chan liveRead
}

type liveRead struct {
	message liveMessage
	err     error
}

type liveServer struct {
	f   *fixture
	url string
}

func startLiveServer(t *testing.T, f *fixture) liveServer {
	t.Helper()
	server := newLiveServer(t, f)
	server.runPublisher(t)
	return server
}

func newLiveServer(t *testing.T, f *fixture) liveServer {
	t.Helper()
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	return liveServer{f: f, url: "ws" + strings.TrimPrefix(server.URL, "http") + "/graphql"}
}

func (s liveServer) runPublisher(t *testing.T) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	published := make(chan error, 1)
	go func() { published <- s.f.env.App.RunEventPublisher(ctx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		if err := <-published; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("event publisher: %v", err)
		}
	})
	t.Cleanup(stop)
	return stop
}

func (s liveServer) subscribe(t *testing.T, user storetest.TestUser, query string) *liveSubscription {
	t.Helper()
	header := http.Header{}
	header.Set("Authorization", bearer(s.f.jwtFor(user)))
	header.Set("Sec-WebSocket-Protocol", "graphql-transport-ws")
	conn, _, err := websocket.DefaultDialer.Dial(s.url, header)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	live := &liveSubscription{t: t, conn: conn}
	var body struct {
		Extensions struct {
			Golem json.RawMessage `json:"golem"`
		} `json:"extensions"`
	}
	require.NoError(t, json.Unmarshal([]byte(s.f.graphQLBody(query)), &body))
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type":    "connection_init",
		"payload": map[string]any{"timezone": "Europe/Paris", "golem": body.Extensions.Golem},
	}))
	require.Equal(t, "connection_ack", live.next().Type)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"id":"1","type":"subscribe","payload":`+s.f.graphQLBody(query)+`}`)))
	opened := live.next()
	require.Equal(t, "next", opened.Type, "the subscription did not open: %s", opened.Payload)
	return live
}

func (live *liveSubscription) next() liveMessage {
	live.t.Helper()
	if live.pending != nil {
		return live.awaitPending(liveMessageWait)
	}
	require.NoError(live.t, live.conn.SetReadDeadline(time.Now().Add(liveMessageWait)))
	var message liveMessage
	require.NoError(live.t, live.conn.ReadJSON(&message))
	return message
}

func (live *liveSubscription) awaitPending(wait time.Duration) liveMessage {
	live.t.Helper()
	select {
	case read := <-live.pending:
		live.pending = nil
		require.NoError(live.t, read.err)
		return read.message
	case <-time.After(wait):
		live.t.Fatalf("no message within %s", wait)
		return liveMessage{}
	}
}

func (live *liveSubscription) requireOpenFor(window time.Duration) {
	live.t.Helper()
	if live.pending == nil {
		pending := make(chan liveRead, 1)
		live.pending = pending
		go func() {
			var message liveMessage
			err := live.conn.SetReadDeadline(time.Now().Add(window + liveMessageWait))
			if err == nil {
				err = live.conn.ReadJSON(&message)
			}
			pending <- liveRead{message: message, err: err}
		}()
	}
	select {
	case read := <-live.pending:
		live.pending = nil
		live.t.Fatalf("the stream should have stayed open, got %q %s (err %v)", read.message.Type, read.message.Payload, read.err)
	case <-time.After(window):
	}
}

func (live *liveSubscription) requireStatuses(want ...string) {
	live.t.Helper()
	var seen []string
	for live.status != want[len(want)-1] {
		message := live.next()
		require.Equal(live.t, "next", message.Type, "the sync run stream ended after %v: %s", seen, message.Payload)
		var payload liveSyncRunPayload
		require.NoError(live.t, json.Unmarshal(message.Payload, &payload))
		if status := payload.Data.SyncRunEvents.Entity.Status; status != live.status {
			live.status = status
			seen = append(seen, status)
		}
	}
	require.Equal(live.t, want, seen)
}

func (live *liveSubscription) requireInvalidated(change string) {
	live.t.Helper()
	message := live.next()
	require.Equal(live.t, "error", message.Type, "the subscription was not invalidated by %s: %s", change, message.Payload)
	var failures []liveFailure
	require.NoError(live.t, json.Unmarshal(message.Payload, &failures))
	require.Len(live.t, failures, 1, "the subscription ended with %s", message.Payload)
	require.Equal(live.t, "GOLEM_SUBSCRIPTION_RESYNC", failures[0].Extensions.Code, "the subscription ended with %s after %s", message.Payload, change)
	require.Equal(live.t, "DEPENDENCY_CHANGED", failures[0].Extensions.Reason, "the subscription ended with %s after %s", message.Payload, change)
}

func addSyncedAccount(t *testing.T, f *fixture, user storetest.TestUser) {
	t.Helper()
	createLiveAccount(t, f, user)
	f.env.Bank.SetTransactions("live", ebfake.TransactionPage{})
	f.env.Bank.SetBalances("live", enablebanking.BalanceEntry{
		BalanceType:   "closingBooked",
		BalanceAmount: enablebanking.Amount{Amount: "1.00", Currency: "EUR"},
	})
}

func createLiveAccount(t *testing.T, f *fixture, user storetest.TestUser) golem.UUID {
	t.Helper()
	ctx := context.Background()
	session, found, err := f.env.System.BankSessions.FindFirst(ctx, store.BankSessions.Where(store.BankSessions.UserID.Eq(user.ID)), store.BankSessions.Select(store.BankSessions.ID))
	require.NoError(t, err)
	require.True(t, found, "the user has no bank session")
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := f.env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(user.ID),
		store.Accounts.BankSessionID.Create(sessionID),
		store.Accounts.AccountKey.Create("key-live"),
		store.Accounts.ExternalID.Create("live"),
		store.Accounts.IBAN.Create("FR76live"),
		store.Accounts.Name.Create("Live account"),
		store.Accounts.Currency.Create("EUR"),
		store.Accounts.AccountType.Create("CACC"),
	), store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	return accountID
}

func holdTheRunAtItsBankFetch(f *fixture) (release func()) {
	released := make(chan struct{})
	f.env.Bank.OnCall(ebfake.GetTransactions, func() { <-released })
	return sync.OnceFunc(func() { close(released) })
}

func startRequestedSync(t *testing.T, f *fixture, user storetest.TestUser) (finished <-chan error) {
	t.Helper()
	row, found, err := f.env.System.SyncRuns.FindFirst(context.Background(),
		store.SyncRuns.Where(store.SyncRuns.UserID.Eq(user.ID)), store.SyncRuns.Select(store.SyncRuns.JobID))
	require.NoError(t, err)
	require.True(t, found, "no sync run was requested")
	jobID, _ := golem.Value(row, store.SyncRuns.JobID).Get()
	done := make(chan error, 1)
	go func() {
		done <- store.RunSync(context.Background(), f.env.System, f.env.Deps, queue.Job[store.SyncPayload]{ID: queue.JobID(jobID)})
	}()
	return done
}

func TestALiveConnectionFollowsAPresentSyncFromRequestToFinish(t *testing.T) {
	f := newFixture(t, withTrustedProxy("10.0.0.0/8"))
	user := syncableUser(t, f)
	addSyncedAccount(t, f, user)
	bankRequiresTheClientAddress(f)
	server := startLiveServer(t, f)
	runs := server.subscribe(t, user, liveSyncRunsQuery)
	attentionBeforeRequest := server.subscribe(t, user, liveAttentionQuery)
	historyBeforeRequest := server.subscribe(t, user, liveHistoryQuery)

	f.requestSyncFromBrowser(user, proxiedBrowser)
	attentionBeforeRequest.requireInvalidated("the requested run")
	historyBeforeRequest.requireInvalidated("the requested run")
	_, kept := storedPSUHeaders(t, f, user)
	require.True(t, kept, "the run should carry the present user's headers")
	attentionBeforeStart := server.subscribe(t, user, liveAttentionQuery)
	historyBeforeStart := server.subscribe(t, user, liveHistoryQuery)
	release := holdTheRunAtItsBankFetch(f)
	t.Cleanup(release)
	finished := startRequestedSync(t, f, user)

	runs.requireStatuses("queued", "running")
	attentionBeforeStart.requireInvalidated("the started run")
	historyBeforeStart.requireInvalidated("the started run")
	attentionBeforeFinish := server.subscribe(t, user, liveAttentionQuery)
	historyBeforeFinish := server.subscribe(t, user, liveHistoryQuery)
	release()
	require.NoError(t, <-finished)
	runs.requireStatuses("succeeded")
	attentionBeforeFinish.requireInvalidated("the finished run")
	historyBeforeFinish.requireInvalidated("the finished run")
}

func TestSyncAvailabilityOpensItsLiveStreamForAdminsAndMembers(t *testing.T) {
	f := newFixture(t)
	member := syncableUser(t, f)
	admin := f.env.AddUser(t, "root", store.RoleAdmin)
	server := startLiveServer(t, f)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("server log:\n%s", f.logs.String())
		}
	})

	for _, user := range []storetest.TestUser{admin, member} {
		t.Run(user.Username, func(t *testing.T) {
			server.subscribe(t, user, `subscription { syncAvailabilityChanges }`)
		})
	}
}

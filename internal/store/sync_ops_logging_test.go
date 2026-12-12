package store_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func logRecords(t *testing.T, env *storetest.Env, message string) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.Lines(env.Logs.String()) {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		if record["msg"] == message {
			records = append(records, record)
		}
	}
	return records
}

func TestAPartialSyncLogsWhyEachFailedAccountFailedInTheBanksWordsAndTheRunsCauseOnce(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-ok", "acc-bad")
	fixture.bankHolds(syncEntries("t", 2), syncBalance("closingBooked", "1.00", "EUR"))
	env.Bank.Fail(syncTransactionsPath(fixture.accounts[1]), ebfake.Fault{Status: 403, Body: `{"error":"ACCESS_DENIED","message":"consent does not cover this account"}`})

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncPartial {
		t.Fatalf("run ended %s, want partial", done.status)
	}
	failures := logRecords(t, env, "sync account failed")
	if len(failures) != 1 {
		t.Fatalf("logged %d account failures, want 1; log:\n%s", len(failures), env.Logs.String())
	}
	failure := failures[0]
	want := map[string]any{
		"level":         "WARN",
		"account_id":    fixture.accounts[1].id.String(),
		"bank":          "Bank",
		"failure":       "access_denied",
		"error":         "enable banking API error: status 403",
		"bank_response": `{"error":"ACCESS_DENIED","message":"consent does not cover this account"}`,
	}
	for field, value := range want {
		if failure[field] != value {
			t.Errorf("failure %s = %v, want %v", field, failure[field], value)
		}
	}
	concluded := logRecords(t, env, "sync run concluded")
	if len(concluded) != 1 || concluded[0]["status"] != string(store.SyncPartial) || concluded[0]["cause"] != "enable banking API error: status 403" {
		t.Fatalf("conclusions = %v, want one partial carrying its cause", concluded)
	}
}

func TestASuccessfulSyncLogsNoFailure(t *testing.T) {
	env := newSyncEnv(t)
	env.StartWorker(t)
	fixture := newSyncFixture(t, env, "alice", "acc-ok")
	fixture.bankHolds(syncEntries("t", 1), syncBalance("closingBooked", "1.00", "EUR"))

	done := awaitSyncRun(t, env, fixture.requestRun(t).id)

	if done.status != store.SyncSucceeded {
		t.Fatalf("run ended %s, want succeeded", done.status)
	}
	if failures := logRecords(t, env, "sync account failed"); len(failures) != 0 {
		t.Fatalf("logged %v for a successful sync", failures)
	}
	if concluded := logRecords(t, env, "sync run concluded"); len(concluded) != 0 {
		t.Fatalf("logged %v for a successful sync, want only failures and partial or failed runs", concluded)
	}
}

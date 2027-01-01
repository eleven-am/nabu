package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
)

func TestFailingMaintenanceTaskIsLoggedAndTheRestStillRun(t *testing.T) {
	logs := &servertest.LogBuffer{}
	var ran []string
	tasks := []maintenanceTask{
		{"first", func(context.Context) error { ran = append(ran, "first"); return errors.New("first broke") }},
		{"second", func(context.Context) error { ran = append(ran, "second"); return nil }},
	}

	runTasks(context.Background(), newLogger(logs), tasks)

	if !slices.Equal(ran, []string{"first", "second"}) {
		t.Fatalf("ran %v, want both tasks", ran)
	}
	if logs.Count(`"task":"first"`) != 1 || logs.Count("first broke") != 1 {
		t.Fatalf("log %s, want the failing task and its error", logs.String())
	}
}

func TestMaintenanceRunsEveryTaskAgainstARealStore(t *testing.T) {
	logs := &servertest.LogBuffer{}
	log := newLogger(logs)
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), log, servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })

	tasks := p.maintenanceTasks()
	runTasks(context.Background(), log, tasks)

	var names []string
	for _, task := range tasks {
		names = append(names, task.name)
	}
	want := []string{"purge expired bank connections", "transition session expiry", "enqueue due syncs", "purge stale oauth clients", "purge expired oauth records", "purge expired MCP records", "purge old sync runs", "enqueue due reminders", "enqueue payee identification"}
	if !slices.Equal(names, want) {
		t.Fatalf("maintenance tasks = %v, want %v", names, want)
	}
	if logs.Count("maintenance task failed") != 0 {
		t.Fatalf("a maintenance task failed on a clean database: %s", logs.String())
	}
}

func TestMaintenancePurgesExpiredOAuthCodes(t *testing.T) {
	logs := &servertest.LogBuffer{}
	log := newLogger(logs)
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), log, servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })
	ctx := context.Background()
	for hash, expiresAt := range map[string]time.Time{
		"expired-code": time.Now().Add(-24 * time.Hour),
		"live-code":    time.Now().Add(time.Hour),
	} {
		if _, err := p.app.System().OAuthCodes.Create(ctx, store.OAuthCodes.Create(
			store.OAuthCodes.Status.Create(store.OAuthCodeIssued),
			store.OAuthCodes.SecretHash.Create(hash),
			store.OAuthCodes.ClientID.Create("client"),
			store.OAuthCodes.RedirectURI.Create("https://client.test/callback"),
			store.OAuthCodes.State.Create("state"),
			store.OAuthCodes.CodeChallenge.Create("challenge"),
			store.OAuthCodes.Resource.Create("https://nabu.test/mcp"),
			store.OAuthCodes.Scope.Create(store.ScopeRead),
			store.OAuthCodes.ExpiresAt.Create(expiresAt),
		)); err != nil {
			t.Fatalf("create code %s: %v", hash, err)
		}
	}

	runTasks(ctx, log, p.maintenanceTasks())

	remaining, err := p.app.System().OAuthCodes.FindMany(ctx, store.OAuthCodes.Select(store.OAuthCodes.SecretHash))
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	if len(remaining) != 1 {
		t.Fatalf("%d oauth codes remain, want only the unexpired one", len(remaining))
	}
	if hash, _ := golem.Value(remaining[0], store.OAuthCodes.SecretHash).Get(); hash != "live-code" {
		t.Fatalf("remaining code is %q, want live-code", hash)
	}
}

func TestStartupRegroupsTheLedgerAndLogsTheRowsWritten(t *testing.T) {
	logs := &servertest.LogBuffer{}

	regroupLedgers(context.Background(), newLogger(logs), func(context.Context) (int, store.LedgerRegroup, error) {
		return 2, store.LedgerRegroup{Inserted: 3, Relinked: 4}, nil
	})

	if logs.Count("regrouped the ledger at startup") != 1 || logs.Count(`"users":2`) != 1 || logs.Count(`"rowsWritten":7`) != 1 {
		t.Fatalf("log %s, want one info line with users and rows written", logs.String())
	}
}

func TestFailedStartupRegroupIsLogged(t *testing.T) {
	logs := &servertest.LogBuffer{}

	regroupLedgers(context.Background(), newLogger(logs), func(context.Context) (int, store.LedgerRegroup, error) {
		return 1, store.LedgerRegroup{}, errors.New("regroup broke")
	})

	if logs.Count("regrouping the ledger at startup failed") != 1 || logs.Count("regroup broke") != 1 || logs.Count("regrouped the ledger at startup") != 0 {
		t.Fatalf("log %s, want the failure logged and no success line", logs.String())
	}
}

func TestProcessRegroupsEveryUserAgainstARealStore(t *testing.T) {
	logs := &servertest.LogBuffer{}
	log := newLogger(logs)
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), log, servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })

	if err := p.regroupEveryLedger(context.Background()); err != nil {
		t.Fatalf("regroup every ledger: %v", err)
	}

	if logs.Count("regrouped the ledger at startup") != 1 {
		t.Fatalf("log %s, want one regroup info line", logs.String())
	}
}

package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/eleven-am/golem/go/events"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
)

func TestMain(m *testing.M) {
	os.Exit(servertest.Run(m))
}

func newLogger(logs *servertest.LogBuffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(logs, nil))
}

func openApp(t *testing.T, jobs jobTypes, log *slog.Logger) *store.App[store.Principal] {
	t.Helper()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "nabu.db")
	if err := applyMigrations(ctx, log, servertest.GolemBin(t), databasePath, config.SQLiteLocal); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	database, err := openDatabase(ctx, config.SQLiteLocal, databasePath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	transport, err := events.NewMemoryTransport(events.MemoryLimits{})
	if err != nil {
		t.Fatalf("create event transport: %v", err)
	}
	var app *store.App[store.Principal]
	app, err = store.Open(ctx, store.WithEventDependencyEvidence(store.Config[store.Principal]{
		Database:            database,
		Queue:               jobs.queueConfig(),
		Pages:               store.NewPageConfig([32]byte{1}),
		QueueFailed:         jobs.failureCallbacks(log, true),
		EventTransport:      transport,
		ReportEventOperator: eventOperatorReporter(log),
		ResolvePrincipal: func(ctx context.Context, principal store.Principal) (store.Actor, error) {
			return store.ResolveActor(ctx, app.System(), principal)
		},
	}))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return app
}

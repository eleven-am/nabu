package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

func TestApplyMigrationsCreatesTheSchemaAndIsRepeatable(t *testing.T) {
	logs := &servertest.LogBuffer{}
	databasePath := filepath.Join(t.TempDir(), "nabu.db")

	for run := range 2 {
		if err := applyMigrations(context.Background(), newLogger(logs), servertest.GolemBin(t), databasePath, config.SQLiteLocal); err != nil {
			t.Fatalf("run %d: %v", run+1, err)
		}
	}

	info, err := os.Stat(databasePath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("database file after migrating: %v, %v", info, err)
	}
	if logs.Count("migrations applied") != 2 {
		t.Fatalf("log %s, want a record per migration run", logs.String())
	}
}

func TestApplyMigrationsWithoutBundledMigrationsNamesTheFix(t *testing.T) {
	bareDir := t.TempDir()
	binary := filepath.Join(bareDir, "golem")
	if err := os.WriteFile(binary, nil, 0o700); err != nil {
		t.Fatal(err)
	}

	err := applyMigrations(context.Background(), newLogger(&servertest.LogBuffer{}), binary, filepath.Join(t.TempDir(), "nabu.db"), config.SQLiteLocal)

	if !errors.Is(err, ErrMigrationsMissing) {
		t.Fatalf("error = %v, want ErrMigrationsMissing", err)
	}
}

func TestApplyMigrationsReportsAFailingGolemRun(t *testing.T) {
	unwritable := filepath.Join(t.TempDir(), "missing-directory", "nabu.db")

	err := applyMigrations(context.Background(), newLogger(&servertest.LogBuffer{}), servertest.GolemBin(t), unwritable, config.SQLiteLocal)

	if err == nil {
		t.Fatal("migrating into a database path whose directory does not exist succeeded")
	}
}

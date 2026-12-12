package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

const (
	sqliteFormatVersionOffset = 18
	sqliteRollbackFormat      = 1
	sqliteWALFormat           = 2
)

func sqliteFormatOf(t *testing.T, path string) (write, read byte) {
	t.Helper()
	header := make([]byte, sqliteFormatVersionOffset+2)
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open database file: %v", err)
	}
	defer func() { _ = file.Close() }()
	if _, err := file.ReadAt(header, 0); err != nil {
		t.Fatalf("read database header: %v", err)
	}
	return header[sqliteFormatVersionOffset], header[sqliteFormatVersionOffset+1]
}

func TestMigrationsKeepTheJournalModeOfTheConfiguredProfile(t *testing.T) {
	cases := []struct {
		profile config.SQLiteProfile
		want    byte
	}{
		{config.SQLiteLocal, sqliteWALFormat},
		{config.SQLiteNetwork, sqliteRollbackFormat},
	}
	for _, tc := range cases {
		t.Run(string(tc.profile), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nabu.db")

			if err := applyMigrations(context.Background(), newLogger(&servertest.LogBuffer{}), servertest.GolemBin(t), path, tc.profile); err != nil {
				t.Fatalf("apply migrations: %v", err)
			}

			if write, read := sqliteFormatOf(t, path); write != tc.want || read != tc.want {
				t.Fatalf("database format after migrating with %s = (%d,%d), want %d", tc.profile, write, read, tc.want)
			}
		})
	}
}

func TestTheNetworkProfileOpensTheDatabaseWithARollbackJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nabu.db")
	ctx := context.Background()
	if err := applyMigrations(ctx, newLogger(&servertest.LogBuffer{}), servertest.GolemBin(t), path, config.SQLiteNetwork); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	database, err := openDatabase(ctx, config.SQLiteNetwork, path)
	if err != nil {
		t.Fatalf("open with the network profile: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	var mode string
	if err := database.UnsafeSQLX().GetContext(ctx, &mode, "PRAGMA journal_mode"); err != nil {
		t.Fatalf("read journal mode: %v", err)
	}
	if mode != "delete" {
		t.Fatalf("journal mode = %q, want delete", mode)
	}
}

func TestAnUnknownProfileIsRefused(t *testing.T) {
	if _, err := openDatabase(context.Background(), config.SQLiteProfile("tape"), filepath.Join(t.TempDir(), "nabu.db")); err == nil {
		t.Fatal("an unknown sqlite profile was accepted")
	}
}

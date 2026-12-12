package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/eleven-am/nabu/internal/config"
)

const migrationsDirName = "migrations"

var ErrMigrationsMissing = errors.New("migrations directory not found next to the golem binary")

func applyMigrations(ctx context.Context, log *slog.Logger, golemBin, databasePath string, profile config.SQLiteProfile) error {
	binary, err := filepath.Abs(golemBin)
	if err != nil {
		return fmt.Errorf("resolve golem binary %q: %w", golemBin, err)
	}
	appDir := filepath.Dir(binary)
	if _, err := os.Stat(filepath.Join(appDir, migrationsDirName)); err != nil {
		return fmt.Errorf("%w: ship %s beside %s (NABU_GOLEM_BIN): %w", ErrMigrationsMissing, migrationsDirName, golemBin, err)
	}
	command := exec.CommandContext(ctx, binary, "migration", "apply",
		"--provider", "sqlite", "--dsn", "file:"+databasePath, "--sqlite-profile", string(profile), "--migrations", migrationsDirName)
	command.Dir = appDir
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("apply migrations: %w\n%s", err, output)
	}
	log.InfoContext(ctx, "migrations applied", "output", strings.TrimSpace(string(output)))
	return nil
}

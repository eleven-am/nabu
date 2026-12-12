package storetest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

var migratedTemplate struct {
	mu   sync.Mutex
	dir  string
	path string
}

func Run(m *testing.M) int {
	code := m.Run()
	migratedTemplate.mu.Lock()
	defer migratedTemplate.mu.Unlock()
	if migratedTemplate.dir != "" {
		_ = os.RemoveAll(migratedTemplate.dir)
	}
	return code
}

func templatePath() (string, error) {
	migratedTemplate.mu.Lock()
	defer migratedTemplate.mu.Unlock()
	if migratedTemplate.path != "" {
		if _, err := os.Stat(migratedTemplate.path); err == nil {
			return migratedTemplate.path, nil
		}
	}
	if migratedTemplate.dir != "" {
		_ = os.RemoveAll(migratedTemplate.dir)
	}
	dir, err := os.MkdirTemp("", "nabu-template-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "template.db")
	if err := applyMigrations(path); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	migratedTemplate.dir, migratedTemplate.path = dir, path
	return path, nil
}

func applyMigrations(databasePath string) error {
	root, err := moduleRoot()
	if err != nil {
		return err
	}
	command := exec.Command("go", "tool", "golem", "migration", "apply",
		"--provider", "sqlite", "--dsn", "file:"+databasePath, "--migrations", "migrations")
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("apply migrations: %w\n%s", err, output)
	}
	return nil
}

func moduleRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("locate storetest source")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", ".."), nil
}

func ensureMigrated(path string) error {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return copyTemplate(path)
	}
	return err
}

func copyTemplate(destination string) error {
	content, err := readTemplate()
	if errors.Is(err, fs.ErrNotExist) {
		content, err = readTemplate()
	}
	if err != nil {
		return fmt.Errorf("read migrated template: %w", err)
	}
	return os.WriteFile(destination, content, 0o600)
}

func readTemplate() ([]byte, error) {
	source, err := templatePath()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(source)
}

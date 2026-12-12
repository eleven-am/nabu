package servertest

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"
)

const (
	golemBinaryName  = "golem"
	migrationsFolder = "migrations"
	appModuleStub    = "module nabuapp\n\ngo 1.26\n"
)

var bundledApp struct {
	once sync.Once
	dir  string
	err  error
}

func Run(m *testing.M) int {
	code := m.Run()
	if bundledApp.dir != "" {
		_ = os.RemoveAll(bundledApp.dir)
	}
	return code
}

func GolemBin(t testing.TB) string {
	t.Helper()
	bundledApp.once.Do(func() {
		bundledApp.dir, bundledApp.err = buildBundledApp()
	})
	if bundledApp.err != nil {
		t.Fatalf("build the bundled golem app directory: %v", bundledApp.err)
	}
	return filepath.Join(bundledApp.dir, golemBinaryName)
}

func buildBundledApp() (string, error) {
	root, err := moduleRoot()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "nabu-app-")
	if err != nil {
		return "", err
	}
	build := exec.Command("go", "build", "-o", filepath.Join(dir, golemBinaryName), "github.com/eleven-am/golem/go/cmd/golem")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build golem: %w\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(appModuleStub), 0o600); err != nil {
		return "", err
	}
	copyMigrations := exec.Command("cp", "-R", filepath.Join(root, migrationsFolder), filepath.Join(dir, migrationsFolder))
	if output, err := copyMigrations.CombinedOutput(); err != nil {
		return "", fmt.Errorf("copy migrations: %w\n%s", err, output)
	}
	return dir, nil
}

func moduleRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("locate servertest source")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", ".."), nil
}

func Bundle() fs.FS {
	return fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>nabu</title>")}}
}

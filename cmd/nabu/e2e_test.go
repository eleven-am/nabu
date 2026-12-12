//go:build e2e

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/eleven-am/nabu/cmd/nabu/e2etest"
	"github.com/eleven-am/nabu/internal/bootstrap"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/webui"
)

const (
	devPort        = 18080
	devPublicURL   = "http://localhost:5173"
	healthTimeout  = 30 * time.Second
	healthPoll     = 25 * time.Millisecond
	stackStopLimit = 15 * time.Second
	webFolder      = "../../web"
	browserTimeout = 10 * time.Minute
)

type stack struct {
	bank         *e2etest.Bank
	backendURL   string
	databasePath string
}

func startStack(t *testing.T, bank *e2etest.Bank, env *servertest.Environment, logs io.Writer) *stack {
	t.Helper()
	bundle, err := webui.Bundle()
	if err != nil {
		t.Fatalf("open embedded ui: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		stopped <- bootstrap.Run(ctx, bootstrap.Options{Lookup: env.Lookup, Logs: logs, Bundle: bundle, Listener: env.Listener()})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(stackStopLimit):
		}
	})
	backendURL := "http://127.0.0.1:" + strconv.Itoa(env.Port)
	awaitHealthy(t, backendURL, stopped)
	databasePath, _ := env.Lookup("NABU_DATABASE_PATH")
	return &stack{bank: bank, backendURL: backendURL, databasePath: databasePath}
}

func awaitHealthy(t *testing.T, backendURL string, stopped <-chan error) {
	t.Helper()
	deadline := time.Now().Add(healthTimeout)
	for {
		response, err := http.Get(backendURL + "/healthz")
		if err == nil {
			status := response.StatusCode
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Fatalf("close health response: %v", closeErr)
			}
			if status == http.StatusOK {
				return
			}
		}
		select {
		case err := <-stopped:
			t.Fatalf("server exited before becoming healthy: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never became healthy (last error %v)", err)
		}
		time.Sleep(healthPoll)
	}
}

func TestSeedBuildsTheDevelopmentDataset(t *testing.T) {
	logs := &servertest.LogBuffer{}
	bank := e2etest.NewBank(t)
	env := servertest.NewEnvironment(t, bank.BaseURL())
	s := startStack(t, bank, env, logs)

	result, err := e2etest.Seed(t.Context(), s.bank, s.backendURL, env.PublicURL, s.databasePath)
	if err != nil {
		t.Fatalf("seed: %v\n%s", err, logs.String())
	}

	t.Logf("sync statuses: %v", result.SyncStatuses)
	if result.Admin.Username == "" || result.Member.Username == "" || result.APIKey == "" || len(result.SyncStatuses) == 0 {
		t.Fatalf("result %+v lacks the seeded users, key or sync runs", result)
	}
}

func TestDevServer(t *testing.T) {
	bank := e2etest.NewBank(t)
	env := servertest.NewEnvironment(t, bank.BaseURL()).
		WithFixedPort(devPort).
		Set("NABU_PUBLIC_URL", devPublicURL)
	s := startStack(t, bank, env, os.Stderr)

	result, err := e2etest.Seed(t.Context(), s.bank, s.backendURL, devPublicURL, s.databasePath)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	fmt.Printf("nabu dev server\n  app:     %s\n  backend: %s\n  admin:   %s / %s\n  member:  %s / %s\n  api key: %s\n  syncs:   %v\n  note:    Sync now becomes available 15 minutes after the first sync\n",
		devPublicURL, s.backendURL, result.Admin.Username, result.Admin.Password, result.Member.Username, result.Member.Password, result.APIKey, result.SyncStatuses)

	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-interrupted.Done()
}

func TestBrowserE2E(t *testing.T) {
	logs := &servertest.LogBuffer{}
	bank := e2etest.NewBank(t)
	env := servertest.NewEnvironment(t, bank.BaseURL())
	s := startStack(t, bank, env, logs)
	result, err := e2etest.Seed(t.Context(), s.bank, s.backendURL, env.PublicURL, s.databasePath)
	if err != nil {
		t.Fatalf("seed: %v\n%s", err, logs.String())
	}

	ctx, cancel := context.WithTimeout(t.Context(), browserTimeout)
	defer cancel()
	playwright := exec.CommandContext(ctx, "npx", "playwright", "test")
	playwright.Dir = filepath.FromSlash(webFolder)
	playwright.Env = append(os.Environ(),
		"BASE_URL="+env.PublicURL,
		"E2E_ADMIN_USERNAME="+result.Admin.Username,
		"E2E_ADMIN_PASSWORD="+result.Admin.Password,
		"E2E_MEMBER_USERNAME="+result.Member.Username,
		"E2E_MEMBER_PASSWORD="+result.Member.Password,
	)
	output, err := playwright.CombinedOutput()
	t.Logf("playwright output:\n%s", output)
	if err != nil {
		t.Fatalf("playwright failed: %v\nserver log:\n%s", err, logs.String())
	}
}

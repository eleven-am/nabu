package server

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/webui"
)

const (
	bootTimeout        = 20 * time.Second
	shutdownTimeout    = 15 * time.Second
	healthProbeTimeout = time.Second
)

func loadConfig(t *testing.T, env *servertest.Environment) config.Config {
	t.Helper()
	cfg, err := config.LoadFrom(env.Lookup)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg
}

func waitForHealth(t *testing.T, env *servertest.Environment) {
	t.Helper()
	deadline := time.Now().Add(bootTimeout)
	probe := &http.Client{Timeout: healthProbeTimeout}
	for {
		response, err := probe.Get(env.PublicURL + "/healthz")
		if err == nil {
			status := response.StatusCode
			_ = response.Body.Close()
			if status == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never became healthy: last error %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServerShutdownWaitsForWorker(t *testing.T) {
	logs := &servertest.LogBuffer{}
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), newLogger(logs), servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- p.serve(ctx, env.Listener(), Build{}) }()
	waitForHealth(t, env)

	cancel()

	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve returned %v after a clean shutdown", err)
		}
	case <-time.After(shutdownTimeout):
		t.Fatal("serve did not return after the context was cancelled")
	}
	if p.healthy.Load() {
		t.Fatal("serve returned while the queue worker was still marked running")
	}
	if err := p.close(); err != nil {
		t.Fatalf("close process: %v", err)
	}
	if _, err := http.Get(env.PublicURL + "/healthz"); err == nil {
		t.Fatal("the listener still accepts connections after shutdown")
	}
}

func TestServerShutdownClosesRequestsThatOutlastTheBudgetAndStillExitsCleanly(t *testing.T) {
	logs := &servertest.LogBuffer{}
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), newLogger(logs), servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	p.shutdownBudget = 200 * time.Millisecond
	release := make(chan struct{})
	entered := make(chan struct{})
	served := p.handler
	p.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow-download" {
			served.ServeHTTP(w, r)
			return
		}
		close(entered)
		<-release
	})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.serve(ctx, env.Listener(), Build{}) }()
	waitForHealth(t, env)
	go func() {
		if response, err := http.Get(env.PublicURL + "/slow-download"); err == nil {
			_ = response.Body.Close()
		}
	}()
	<-entered

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned %v after a request outlasted the shutdown budget", err)
		}
	case <-time.After(shutdownTimeout):
		t.Fatal("serve did not return after the context was cancelled")
	}
	if err := p.close(); err != nil {
		t.Fatalf("close process: %v", err)
	}
}

func TestListenReturnsAnErrorWhenThePortIsTaken(t *testing.T) {
	occupied, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	t.Cleanup(func() { _ = occupied.Close() })

	listener, err := Listen(occupied.Addr().(*net.TCPAddr).Port)

	if err == nil {
		_ = listener.Close()
		t.Fatal("listen succeeded on an occupied port")
	}
}

func TestRunWithoutBundledMigrationsFailsBeforeOpeningTheDatabase(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test")
	env.Set("NABU_GOLEM_BIN", t.TempDir()+"/golem")

	err := Run(context.Background(), loadConfig(t, env), Build{}, newLogger(&servertest.LogBuffer{}), servertest.Bundle(), env.Listener())

	if !errors.Is(err, ErrMigrationsMissing) {
		t.Fatalf("error = %v, want ErrMigrationsMissing", err)
	}
}

func TestRunRefusesToStartWithoutAUIBundle(t *testing.T) {
	cases := map[string]fs.FS{
		"no bundle":                nil,
		"bundle without the shell": fstest.MapFS{"assets/app.js": {Data: []byte("x")}},
	}
	for name, bundle := range cases {
		t.Run(name, func(t *testing.T) {
			env := servertest.NewEnvironment(t, "http://bank.test")

			err := Run(context.Background(), loadConfig(t, env), Build{}, newLogger(&servertest.LogBuffer{}), bundle, env.Listener())

			if !errors.Is(err, webui.ErrBundleMissing) {
				t.Fatalf("error = %v, want ErrBundleMissing", err)
			}
			if _, statErr := os.Stat(env.DatabasePath()); statErr == nil {
				t.Fatal("the database was created although the bundle was refused")
			}
		})
	}
}

func TestServerServesTheShellAtClientRoutesAndKeepsAPIRoutes(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), newLogger(&servertest.LogBuffer{}), servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- p.serve(ctx, env.Listener(), Build{}) }()
	t.Cleanup(func() {
		cancel()
		<-served
	})
	waitForHealth(t, env)

	shell, err := http.Get(env.PublicURL + "/transactions")
	if err != nil {
		t.Fatalf("get shell: %v", err)
	}
	defer func() { _ = shell.Body.Close() }()
	health, err := http.Get(env.PublicURL + "/healthz")
	if err != nil {
		t.Fatalf("get health: %v", err)
	}
	defer func() { _ = health.Body.Close() }()

	if shell.StatusCode != http.StatusOK || shell.Header.Get("X-Frame-Options") != "DENY" || shell.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("shell status %d headers %v, want 200 with the UI security headers", shell.StatusCode, shell.Header)
	}
	if health.StatusCode != http.StatusOK || health.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("health status %d headers %v, want the API handler without UI headers", health.StatusCode, health.Header)
	}
}

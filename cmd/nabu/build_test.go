package main

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/bootstrap"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

func TestStartupLogCarriesTheLinkerSetBuild(t *testing.T) {
	previousVersion, previousCommit := version, commit
	t.Cleanup(func() { version, commit = previousVersion, previousCommit })
	version, commit = "v9.9.9", "abc1234"
	env := servertest.NewEnvironment(t, "http://bank.test").Set("NABU_LOG_LEVEL", "info")
	logs := &servertest.LogBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		stopped <- bootstrap.Run(ctx, bootstrap.Options{Lookup: env.Lookup, Logs: logs, Bundle: servertest.Bundle(), Listener: env.Listener(), Build: currentBuild()})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(shutdownTimeout):
		}
	})

	logs.WaitFor(t, `"msg":"nabu serving"`, startupTimeout)

	for _, want := range []string{`"version":"v9.9.9"`, `"commit":"abc1234"`} {
		if logs.Count(want) == 0 {
			t.Fatalf("startup log lacks %s; log:\n%s", want, logs.String())
		}
	}
}

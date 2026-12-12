//go:build e2e

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eleven-am/nabu/cmd/nabu/e2etest"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

func TestEveryWebDocumentRunsAgainstTheRealServer(t *testing.T) {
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
	sweep := exec.CommandContext(ctx, "npx", "vitest", "run", "--config", "vitest.contract.config.ts")
	sweep.Dir = filepath.FromSlash(webFolder)
	sweep.Env = append(os.Environ(),
		"NABU_CONTRACT_URL="+s.backendURL,
		"NABU_CONTRACT_ORIGIN="+env.PublicURL,
		"NABU_CONTRACT_ADMIN="+result.Admin.Username,
		"NABU_CONTRACT_MEMBER="+result.Member.Username,
		"NABU_CONTRACT_PASSWORD="+result.Admin.Password,
	)
	output, err := sweep.CombinedOutput()
	t.Logf("contract sweep output:\n%s", output)
	if err != nil {
		t.Fatalf("contract sweep failed: %v\nserver log:\n%s", err, logs.String())
	}
}

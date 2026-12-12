//go:build e2e

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
)

func TestEveryWebDocumentFitsTheServerLimits(t *testing.T) {
	directory := t.TempDir()
	profile := filepath.Join(directory, "profile.json")
	requests := filepath.Join(directory, "requests.json")
	encoded, err := httpapi.DocumentCheckProfile()
	if err != nil {
		t.Fatalf("document check profile: %v", err)
	}
	if err := os.WriteFile(profile, encoded, 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), browserTimeout)
	defer cancel()
	export := exec.CommandContext(ctx, "npx", "vitest", "run", "--config", "vitest.documents.config.ts")
	export.Dir = filepath.FromSlash(webFolder)
	export.Env = append(os.Environ(), "NABU_DOCUMENT_CHECKS="+requests)
	if output, err := export.CombinedOutput(); err != nil {
		t.Fatalf("export document checks: %v\n%s", err, output)
	}

	check := exec.CommandContext(ctx, "go", "tool", "golem", "check-documents", "--profile", profile, "--requests", requests)
	output, err := check.CombinedOutput()
	t.Logf("golem check-documents:\n%s", output)
	if err != nil {
		t.Fatalf("a web document exceeds the server limits: %v", err)
	}
}

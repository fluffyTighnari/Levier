// Levier — host runner service command tests.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerServiceUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runRunnerService(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("no action code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "usage:") {
		t.Fatalf("no action usage = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runRunnerService([]string{"unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown action code = %d, want 2", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runRunnerService([]string{"help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "--config") {
		t.Fatalf("help = %q", stdout.String())
	}
}

func TestRunnerServiceInstallRequiresConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	if code := runRunnerService([]string{"install", "--config", missing}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing config code = %d, want 2; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "runner service install") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

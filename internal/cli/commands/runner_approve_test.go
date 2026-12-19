// Levier — host runner approval command tests.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

func TestRunnerApproveAndRevoke(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "runner.yaml")
	body := "token: token\nsandbox:\n  workspace_root: \"./data\"\nspecs:\n  - name: dummy\n    kind: app\n    command: [\"cmd\", \"/c\", \"exit\", \"0\"]\n    cwd: \"" +
		strings.ReplaceAll(dir, "\\", "/") + "\"\n"
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatalf("write runner config: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := runRunnerApprove([]string{"rev_TEST", "--config", configPath, "--by", "alice"}, &stdout, &stderr); code != 0 {
		t.Fatalf("approve code = %d, stderr = %s", code, stderr.String())
	}
	manager, err := workspace.New(filepath.Join(dir, "data"), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	approval, ok, err := manager.RevisionApproval("rev_TEST")
	if err != nil || !ok || approval.ApprovedBy != "alice" {
		t.Fatalf("approval = %+v, %v, %v", approval, ok, err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runRunnerRevoke([]string{"rev_TEST", "--config", configPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("revoke code = %d, stderr = %s", code, stderr.String())
	}
	if _, ok, err := manager.RevisionApproval("rev_TEST"); err != nil || ok {
		t.Fatalf("approval after revoke = %v, %v", ok, err)
	}
}

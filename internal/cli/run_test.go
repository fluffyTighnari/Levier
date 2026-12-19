// Levier - shared CLI entry point tests.
// Copyright 2026 The Levier Authors.
package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUsesInjectedEnvironmentAndStdio(t *testing.T) {
	root := t.TempDir()
	processHome := filepath.Join(root, "process-home")
	injectedHome := filepath.Join(root, "injected-home")
	if err := os.MkdirAll(injectedHome, 0o700); err != nil {
		t.Fatal(err)
	}
	profile := "server: http://injected.example:3520\ncredentials: " + filepath.ToSlash(filepath.Join(root, "credentials.json")) + "\n"
	if err := os.WriteFile(filepath.Join(injectedHome, "config.yaml"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEVIER_HOME", processHome)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_APP_CREDENTIALS", "")

	var stdout, stderr bytes.Buffer
	code := Run(
		[]string{"setup", "--show", "--json"},
		Stdio{In: strings.NewReader(""), Out: &stdout, Err: &stderr},
		[]string{"LEVIER_HOME=" + injectedHome},
	)
	if code != 0 {
		t.Fatalf("Run = %d, stderr = %s", code, stderr.String())
	}
	var result struct {
		Server string `json:"server"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode setup output: %v (%s)", err, stdout.String())
	}
	if result.Server != "http://injected.example:3520" {
		t.Fatalf("server = %q, want injected profile server", result.Server)
	}
}

// Levier — destructive confirmation and dry-run rule tests.
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownVolumesRequiresConfirmation(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	compose := filepath.Join(t.TempDir(), "docker-compose.yml")
	if err := os.WriteFile(compose, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEVIER_COMPOSE_FILE", compose)
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"down", "--volumes"}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("down --volumes without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CONFIRMATION_REQUIRED") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestDownRejectsDryRunWithYes(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"down", "--dry-run", "--yes"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("down --dry-run --yes = %d, want 2; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "mutually exclusive") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestStackDownVolumesRequiresConfirmation(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	compose := filepath.Join(t.TempDir(), "docker-compose.yml")
	if err := os.WriteFile(compose, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEVIER_COMPOSE_FILE", compose)
	var stdout, stderr bytes.Buffer
	code := runStack([]string{"down", "--volumes"}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("stack down --volumes without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
}

func TestModelRemoveJSONConfirmationEnvelope(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := runProviderRemove([]string{"--name", "deepseek", "--server", "http://127.0.0.1:1", "--admin-token", "admin", "--json"}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("model remove without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("json mode wrote stderr: %s", stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIRMATION_REQUIRED" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestSetupResetJSONConfirmationEnvelope(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := runSetup([]string{"--reset", "--server", "http://127.0.0.1:3520", "--json"}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("setup --reset without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestRuntimeInitForceRequiresConfirmation(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("runtime.py", []byte("# existing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit([]string{"--force"}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("runtime init --force without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
	data, err := os.ReadFile("runtime.py")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "# existing\n" {
		t.Fatalf("runtime.py was overwritten without confirmation")
	}
}

func TestInitForceRequiresConfirmation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("LEVIER_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, []byte(`{"credential_version":1,"app_id":"app_1","api_key":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runInit([]string{
		"--name", "demo", "--force", "--credentials-out", path,
		"--server", "http://127.0.0.1:1", "--admin-token", "admin", "--json",
	}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("init --force without --yes = %d, want 5; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestMaintenancePruneJSONDryRunAndYesConflict(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := runMaintenancePrune([]string{"--json", "--dry-run", "--yes"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("prune --dry-run --yes --json = %d, want 2; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

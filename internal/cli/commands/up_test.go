package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalAdminTokenPrefersEnvironment(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("LEVIER_ADMIN_TOKEN=from-dot-env\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Setenv("LEVIER_ADMIN_TOKEN", "from-environment")
	if got := localAdminToken(dir); got != "from-environment" {
		t.Fatalf("localAdminToken() = %q", got)
	}
}

func TestLocalRuntimeTokenReadsStackDotEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEVIER_RUNTIME_TOKEN", "")
	if err := os.WriteFile(
		filepath.Join(dir, ".env"),
		[]byte("LEVIER_RUNTIME_TOKEN=stack-runtime-token\n"),
		0o600,
	); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if got := localRuntimeToken(dir); got != "stack-runtime-token" {
		t.Fatalf("localRuntimeToken() = %q", got)
	}
}

func TestLocalAdminTokenReadsStackDotEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	if err := os.WriteFile(
		filepath.Join(dir, ".env"),
		[]byte("OTHER=value\nLEVIER_ADMIN_TOKEN=\"from-dot-env\"\n"),
		0o600,
	); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if got := localAdminToken(dir); got != "from-dot-env" {
		t.Fatalf("localAdminToken() = %q", got)
	}
}

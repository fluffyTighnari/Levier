// Levier — token resolution precedence tests.
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

func clearTokenEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"LEVIER_RUNTIME_TOKEN", "LEVIER_RUNTIME_TOKEN_FILE",
		"LEVIER_RUNNER_TOKEN", "LEVIER_RUNNER_TOKEN_FILE",
		"LEVIER_ADMIN_TOKEN", "LEVIER_HTTP_ADMIN_TOKEN", "LEVIER_HTTP_ADMIN_TOKEN_FILE",
		"LEVIER_MIDDLEWARE_ADDRESS", "LEVIER_SERVER",
	} {
		t.Setenv(key, "")
	}
}

func TestResolveRuntimeTokenPrecedence(t *testing.T) {
	clearTokenEnv(t)
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	if _, err := saveProfile(cliProfile{
		Server:            "http://127.0.0.1:3520",
		RuntimeToken:      "example-profile-runtime-token",
		MiddlewareAddress: "127.0.0.1:3522",
	}); err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(t.TempDir(), "runtime.token")
	if err := os.WriteFile(tokenFile, []byte("file-runtime-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "runtime.yaml")
	if err := os.WriteFile(configFile, []byte("middleware:\n  auth_token: config-runtime-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Profile token bound to matching gRPC endpoint.
	if got, err := resolveRuntimeToken("", "", "", false, "127.0.0.1:3522"); err != nil || got != "example-profile-runtime-token" {
		t.Fatalf("profile token = %q, %v", got, err)
	}
	// Loopback aliases with the same port are equivalent.
	if got, err := resolveRuntimeToken("", "", "", false, "localhost:3522"); err != nil || got != "example-profile-runtime-token" {
		t.Fatalf("profile token loopback = %q, %v", got, err)
	}
	// Different gRPC endpoint must not receive profile token -> missing credential exit 3.
	if _, err := resolveRuntimeToken("", "", "", false, "127.0.0.1:9999"); clierr.ExitCode(err) != 3 {
		t.Fatalf("mismatched port exit = %d", clierr.ExitCode(err))
	}
	// Explicit runtime YAML wins over profile token when config is explicit.
	if got, err := resolveRuntimeToken("", "", configFile, true, "127.0.0.1:3522"); err != nil || got != "config-runtime-token" {
		t.Fatalf("config token = %q, %v", got, err)
	}
	// Config auth_token_file resolves relative to the config directory.
	relativeConfig := filepath.Join(configDir, "relative.yaml")
	if err := os.WriteFile(relativeConfig, []byte("middleware:\n  auth_token_file: runtime.token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "runtime.token"), []byte("relative-config-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveRuntimeToken("", "", relativeConfig, true, "127.0.0.1:3522"); err != nil || got != "relative-config-token" {
		t.Fatalf("config token_file = %q, %v", got, err)
	}
	// Environment token wins over config YAML.
	t.Setenv("LEVIER_RUNTIME_TOKEN", "env-runtime-token")
	if got, err := resolveRuntimeToken("", "", configFile, true, "127.0.0.1:3522"); err != nil || got != "env-runtime-token" {
		t.Fatalf("env token = %q, %v", got, err)
	}
	t.Setenv("LEVIER_RUNTIME_TOKEN", "")
	// Environment token file is next.
	t.Setenv("LEVIER_RUNTIME_TOKEN_FILE", tokenFile)
	if got, err := resolveRuntimeToken("", "", configFile, true, "127.0.0.1:3522"); err != nil || got != "file-runtime-token" {
		t.Fatalf("env token file = %q, %v", got, err)
	}
	// Explicit token file wins over environment.
	if got, err := resolveRuntimeToken("", tokenFile, configFile, true, "127.0.0.1:3522"); err != nil || got != "file-runtime-token" {
		t.Fatalf("explicit token file = %q, %v", got, err)
	}
	// Explicit token wins over everything.
	if got, err := resolveRuntimeToken("explicit-runtime-token", "", configFile, true, "127.0.0.1:3522"); err != nil || got != "explicit-runtime-token" {
		t.Fatalf("explicit token = %q, %v", got, err)
	}
	// Token flag and token-file are mutually exclusive -> exit 2.
	if _, err := resolveRuntimeToken("explicit", tokenFile, "", false, "127.0.0.1:3522"); clierr.ExitCode(err) != 2 {
		t.Fatalf("conflict exit = %d, err=%v", clierr.ExitCode(err), err)
	}
	// Missing explicit token file -> exit 2.
	if _, err := resolveRuntimeToken("", filepath.Join(t.TempDir(), "missing.token"), "", false, "127.0.0.1:3522"); clierr.ExitCode(err) != 2 {
		t.Fatalf("missing token file exit = %d, err=%v", clierr.ExitCode(err), err)
	}
}

func TestSameGRPCEndpoint(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"127.0.0.1:3522", "localhost:3522", true},
		{"localhost:3522", "[::1]:3522", true},
		{"127.0.0.1:3522", "127.0.0.1:3523", false},
		{"tcp://127.0.0.1:3522", "127.0.0.1:3522", true},
		{"127.0.0.1:3522", "remote.example:3522", false},
	}
	for _, test := range cases {
		if got := sameGRPCEndpoint(test.a, test.b); got != test.want {
			t.Errorf("sameGRPCEndpoint(%q, %q) = %v, want %v", test.a, test.b, got, test.want)
		}
	}
}

func TestDaemonAndAdminTokensFromControlConfig(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("LEVIER_HOME", t.TempDir())
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "admin.token")
	if err := os.WriteFile(tokenFile, []byte("config-admin-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "levier.yaml")
	content := "grpc:\n  daemon_tokens:\n    daemon-a: daemon-a-token\n    \"*\": shared-token\nhttp:\n  admin_token_file: admin.token\n"
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	token, cliErr := daemonTokenFromConfig(configPath, "daemon-a")
	if cliErr != nil || token != "daemon-a-token" {
		t.Fatalf("specific daemon token = %q, %v", token, cliErr)
	}
	token, cliErr = daemonTokenFromConfig(configPath, "unknown-daemon")
	if cliErr != nil || token != "shared-token" {
		t.Fatalf("shared daemon token = %q, %v", token, cliErr)
	}
	admin, cliErr := adminTokenFromConfig(configPath)
	if cliErr != nil || admin != "config-admin-token" {
		t.Fatalf("config admin token = %q, %v", admin, cliErr)
	}
	// Invalid config path is a config error (exit 2).
	if _, err := daemonTokenFromConfig(filepath.Join(dir, "missing.yaml"), "daemon-a"); clierr.ExitCode(err) != 2 {
		t.Fatalf("missing config exit = %d", clierr.ExitCode(err))
	}
}

func TestDaemonCheckJSONMissingTokenEnvelope(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_DAEMON_TOKEN", "")
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	var stdout, stderr bytes.Buffer
	code := runDaemonCheck([]string{"--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("daemon check without tokens = %d, want 3; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "AUTH_REQUIRED" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestValidateRuntimeConfigFile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.yaml")
	if err := validateRuntimeConfigFile(missing); err == nil || err.ExitCode() != 2 {
		t.Fatalf("missing runtime config error = %v", err)
	}
	invalid := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(invalid, []byte("middleware: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeConfigFile(invalid); err == nil || err.ExitCode() != 2 {
		t.Fatalf("invalid runtime config error = %v", err)
	}
	valid := filepath.Join(dir, "valid.yaml")
	if err := os.WriteFile(valid, []byte("middleware:\n  address: 127.0.0.1:3522\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeConfigFile(valid); err != nil {
		t.Fatalf("valid runtime config error = %v", err)
	}
}

func TestRunnerMissingTokenExit3(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("LEVIER_HOME", t.TempDir())
	dir := t.TempDir()
	config := filepath.Join(dir, "runner.yaml")
	content := "runner_id: test-runner\nserver: http://127.0.0.1:3520\nspecs:\n  - name: demo\n    kind: process\n    command: [\"echo\", \"hi\"]\n    cwd: .\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runRunner([]string{"--config", config}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("runner without token = %d, want 3; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "token is required") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestRunnerTokenFlagAndFileConflict(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("LEVIER_HOME", t.TempDir())
	dir := t.TempDir()
	config := filepath.Join(dir, "runner.yaml")
	content := "runner_id: test-runner\nserver: http://127.0.0.1:3520\nspecs:\n  - name: demo\n    kind: process\n    command: [\"echo\", \"hi\"]\n    cwd: .\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(dir, "runner.token")
	if err := os.WriteFile(tokenFile, []byte("runner-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runRunner([]string{"--config", config, "--token", "x", "--token-file", tokenFile}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("runner --token + --token-file = %d, want 2; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "mutually exclusive") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

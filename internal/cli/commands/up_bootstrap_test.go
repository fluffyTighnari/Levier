package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func resetStackEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"POSTGRES_PASSWORD",
		"LEVIER_ADMIN_TOKEN",
		"LEVIER_CONSOLE_TOKEN",
		"LEVIER_RUNNER_TOKEN",
		"LEVIER_RUNTIME_TOKEN",
		"LEVIER_ENV_FILE",
		"LEVIER_COMPOSE_FILE",
		"LEVIER_SERVER",
		"LEVIER_CONSOLE_URL",
		"LEVIER_APP_NAME",
		"LEVIER_RUNNER_CONFIG",
		"LEVIER_RUNTIME_HOST_WORKSPACE_ROOT",
		"LEVIER_RUNTIME_HOST_REVISION_ROOT",
	} {
		t.Setenv(key, "")
	}
}

func writeTestCompose(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("LEVIER_HOME", t.TempDir())
	resetStackEnv(t)
	t.Setenv("LEVIER_STACK_FILE", "")
	if err := os.WriteFile("docker-compose.yml", []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPrepareStackEnvGeneratesSecretsAndPreservesExistingValues(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	initial := "OTHER=value\r\n# keep this comment\r\nLEVIER_ADMIN_TOKEN=keep-me\r\n"
	if err := os.WriteFile(envFile, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	deps := stackEnvDeps{
		postgresPassword: func() string { return "" },
		pgdataExists:     func() bool { return false },
	}
	var stderr bytes.Buffer
	if err := prepareStackEnv(projectDir, envFile, false, deps, &stderr); err != nil {
		t.Fatalf("prepareStackEnv: %v", err)
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"OTHER=value", "# keep this comment", "LEVIER_ADMIN_TOKEN=keep-me"} {
		if !strings.Contains(text, want) {
			t.Fatalf(".env missing %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "LEVIER_ADMIN_TOKEN=") != 1 {
		t.Fatalf(".env has unexpected admin token entries:\n%s", text)
	}
	lines, _, err := readEnvLines(envFile)
	if err != nil {
		t.Fatal(err)
	}
	values := parseEnvValues(lines)
	if values["LEVIER_ADMIN_TOKEN"] != "keep-me" {
		t.Fatalf("admin token = %q, want preserved value", values["LEVIER_ADMIN_TOKEN"])
	}
	for _, key := range append([]string{"POSTGRES_PASSWORD"}, stackSecretKeys...) {
		value := values[key]
		if value == "" {
			t.Fatalf("%s was not set", key)
		}
		if key != "LEVIER_ADMIN_TOKEN" && len(value) != 64 {
			t.Fatalf("%s length = %d, want 64", key, len(value))
		}
		if strings.Contains(stderr.String(), value) {
			t.Fatalf("stderr leaked generated secret for %s", key)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(envFile)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Fatalf(".env permissions = %04o, want 0600", perm)
		}
	}
	for _, dir := range stackDataDirs {
		if info, err := os.Stat(filepath.Join(projectDir, filepath.FromSlash(dir))); err != nil || !info.IsDir() {
			t.Fatalf("data directory %s was not created: %v", dir, err)
		}
	}
}

func TestPrepareStackEnvRejectsWeakTokensUnlessAllowed(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	if err := os.WriteFile(envFile, []byte("LEVIER_ADMIN_TOKEN=admin-change-me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := stackEnvDeps{
		postgresPassword: func() string { return "" },
		pgdataExists:     func() bool { return false },
	}
	var stderr bytes.Buffer
	err := prepareStackEnv(projectDir, envFile, false, deps, &stderr)
	if err == nil || !strings.Contains(err.Error(), "LEVIER_ADMIN_TOKEN") {
		t.Fatalf("prepareStackEnv error = %v, want weak admin token rejection", err)
	}

	stderr.Reset()
	if err := prepareStackEnv(projectDir, envFile, true, deps, &stderr); err != nil {
		t.Fatalf("prepareStackEnv with allow weak: %v", err)
	}
	if !strings.Contains(stderr.String(), "LEVIER_ADMIN_TOKEN") {
		t.Fatalf("expected weak token warning, got %q", stderr.String())
	}
	if strings.Contains(stderr.String(), "admin-change-me") {
		t.Fatalf("warning leaked weak token value: %q", stderr.String())
	}
}

func TestPrepareStackEnvChecksEnvironmentOverridesForWeakTokens(t *testing.T) {
	resetStackEnv(t)
	t.Setenv("LEVIER_RUNTIME_TOKEN", "change-me")
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	deps := stackEnvDeps{
		postgresPassword: func() string { return "" },
		pgdataExists:     func() bool { return false },
	}
	err := prepareStackEnv(projectDir, envFile, false, deps, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "LEVIER_RUNTIME_TOKEN") {
		t.Fatalf("prepareStackEnv error = %v, want environment override weak token rejection", err)
	}
}

func TestPrepareStackEnvPreservesRunningPostgresPassword(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	deps := stackEnvDeps{
		postgresPassword: func() string { return "running-secret" },
		pgdataExists:     func() bool { return true },
	}
	if err := prepareStackEnv(projectDir, envFile, false, deps, &bytes.Buffer{}); err != nil {
		t.Fatalf("prepareStackEnv: %v", err)
	}
	lines, _, err := readEnvLines(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := parseEnvValues(lines)["POSTGRES_PASSWORD"]; got != "running-secret" {
		t.Fatalf("POSTGRES_PASSWORD = %q, want running container password", got)
	}
}

func TestPrepareStackEnvRejectsPgdataWithoutPassword(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	deps := stackEnvDeps{
		postgresPassword: func() string { return "" },
		pgdataExists:     func() bool { return true },
	}
	err := prepareStackEnv(projectDir, envFile, false, deps, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "pgdata") {
		t.Fatalf("prepareStackEnv error = %v, want pgdata guidance", err)
	}
	if _, statErr := os.Stat(envFile); !os.IsNotExist(statErr) {
		t.Fatalf("prepareStackEnv wrote .env despite error: %v", statErr)
	}
}

func TestPrepareStackEnvRejectsMismatchedPostgresPassword(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	envFile := filepath.Join(projectDir, ".env")
	if err := os.WriteFile(envFile, []byte("POSTGRES_PASSWORD=file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := stackEnvDeps{
		postgresPassword: func() string { return "different-secret" },
		pgdataExists:     func() bool { return false },
	}
	err := prepareStackEnv(projectDir, envFile, false, deps, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "POSTGRES_PASSWORD") {
		t.Fatalf("prepareStackEnv error = %v, want password mismatch", err)
	}
}

func TestUpDryRunBuildAndHostFlags(t *testing.T) {
	writeTestCompose(t)
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"up", "--dry-run", "--build"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("up --dry-run --build = %d, stderr = %s", code, stderr.String())
	}
	output := stdout.String()
	if !strings.Contains(output, " build ") || !strings.Contains(output, "react-runtime") {
		t.Fatalf("--build plan missing build command: %s", output)
	}
	if !strings.Contains(output, " up --detach ") {
		t.Fatalf("--build plan missing up command: %s", output)
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{
		"up", "--dry-run", "--mode", "host", "--profile", "dev",
		"--runner-config", "custom.yaml", "--no-build",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("up host dry-run = %d, stderr = %s", code, stderr.String())
	}
	output = stdout.String()
	for _, want := range []string{"--profile dev", "postgres", "levier", "console", "docker-socket-proxy", "mcp-runtime", "# after readiness: start host runner", "custom.yaml"} {
		if !strings.Contains(output, want) {
			t.Fatalf("host dry-run output missing %q: %s", want, output)
		}
	}
	if strings.Contains(output, "react-runtime") || strings.Contains(output, "echo-runtime") {
		t.Fatalf("host dry-run should not start built-in runtime containers: %s", output)
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"up", "--dry-run", "--build", "--no-build"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--build and --no-build") {
		t.Fatalf("conflicting build flags = %d, stderr = %s", code, stderr.String())
	}
}

func TestUpDryRunDemoPlansAgentInitialization(t *testing.T) {
	dir := writeTestCompose(t)
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"up", "--dry-run", "--demo"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("up --dry-run --demo = %d, stderr = %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 3 {
		t.Fatalf("unexpected demo plan: %s", stdout.String())
	}
	if !strings.Contains(lines[0], " up --detach ") || strings.HasSuffix(strings.TrimSpace(lines[0]), " agent") {
		t.Fatalf("first up command should start core services only: %s", lines[0])
	}
	if !strings.Contains(lines[1], demoAppName()) || !strings.Contains(lines[1], filepath.Join(dir, "data", "agent", "credentials.json")) {
		t.Fatalf("demo plan missing credentials step: %s", lines[1])
	}
	if !strings.Contains(lines[2], " up --detach agent") {
		t.Fatalf("demo plan missing agent start: %s", lines[2])
	}
}

func TestDownDryRunReportsHostRunnerWithoutStopping(t *testing.T) {
	dir := writeTestCompose(t)
	paths := newHostRunnerPaths(dir)
	if err := os.MkdirAll(filepath.Dir(paths.pidFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.pidFile, []byte("12345\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"down", "--dry-run", "--volumes"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("down --dry-run = %d, stderr = %s", code, stderr.String())
	}
	output := stdout.String()
	if !strings.Contains(output, "down --remove-orphans --volumes") {
		t.Fatalf("down plan missing compose command: %s", output)
	}
	if _, err := os.Stat(paths.pidFile); err != nil {
		t.Fatalf("dry-run removed runner pid file: %v", err)
	}
}

func TestStopHostRunnerCleansStalePIDFile(t *testing.T) {
	dir := t.TempDir()
	paths := newHostRunnerPaths(dir)
	if err := os.MkdirAll(filepath.Dir(paths.pidFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.pidFile, []byte("99999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := stopHostRunner(dir, false, &stdout); err != nil {
		t.Fatalf("stopHostRunner: %v", err)
	}
	if _, err := os.Stat(paths.pidFile); !os.IsNotExist(err) {
		t.Fatalf("stale pid file was not removed: %v", err)
	}
}

func TestLogsDryRunForwardsTailAndServiceNames(t *testing.T) {
	writeTestCompose(t)
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"logs", "--dry-run", "--tail", "50", "-f", "levier", "console"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("logs --dry-run = %d, stderr = %s", code, stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{"logs", "--tail=50", "--follow", "levier", "console"} {
		if !strings.Contains(output, want) {
			t.Fatalf("logs plan missing %q: %s", want, output)
		}
	}
}

func TestResolveStackEnvFileUsesEnvironmentRelativeToProject(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	t.Setenv("LEVIER_ENV_FILE", "custom.env")
	got, err := resolveStackEnvFile(projectDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(projectDir, "custom.env"); got != want {
		t.Fatalf("resolveStackEnvFile() = %q, want %q", got, want)
	}
	otherDir := t.TempDir()
	t.Chdir(otherDir)
	got, err = resolveStackEnvFile(projectDir, "explicit.env")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(otherDir, "explicit.env"); got != want {
		t.Fatalf("explicit env file = %q, want %q", got, want)
	}
}

func TestComposeProcessEnvSetsProjectHostPaths(t *testing.T) {
	resetStackEnv(t)
	projectDir := t.TempDir()
	env := composeProcessEnv(stackTarget{projectDir: projectDir})
	workspace := "LEVIER_RUNTIME_HOST_WORKSPACE_ROOT=" + filepath.Join(projectDir, "data", "workspaces")
	revision := "LEVIER_RUNTIME_HOST_REVISION_ROOT=" + filepath.Join(projectDir, "data", "revisions")
	foundWorkspace, foundRevision := false, false
	for _, item := range env {
		if item == workspace {
			foundWorkspace = true
		}
		if item == revision {
			foundRevision = true
		}
	}
	if !foundWorkspace || !foundRevision {
		t.Fatalf("composeProcessEnv missing project host paths:\nworkspace=%v revision=%v", foundWorkspace, foundRevision)
	}
}

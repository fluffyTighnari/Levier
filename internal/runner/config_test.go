package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeRunnerConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "runner.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfigAndSpecHash(t *testing.T) {
	cwd := t.TempDir()
	path := writeRunnerConfig(t, `
runner_id: "host-1"
server: "http://127.0.0.1:3520"
token: "runner-token"
interval: "1s"
sandbox:
  workspace_root: "sandbox-data"
  python: "python3"
  network: "none"
  memory_bytes: 134217728
  nano_cpus: 250000000
  pids_limit: 64
  timeout: "5s"
specs:
  - name: "counter"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "`+strings.ReplaceAll(cwd, "\\", "/")+`"
    env:
      LEVIER_SERVER: "http://127.0.0.1:3520"
    stop_timeout: "3s"
    restart: "on-failure"
    restart_backoff: "2s"
    restart_max_backoff: "5s"
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.RunnerID != "host-1" || cfg.Interval.Std() != time.Second || len(cfg.Specs) != 1 {
		t.Fatalf("cfg = %+v", cfg)
	}
	spec := cfg.Specs[0]
	if spec.StopTimeoutValue() != 3*time.Second {
		t.Fatalf("stop timeout = %v", spec.StopTimeoutValue())
	}
	if spec.RestartPolicy() != RestartOnFailure {
		t.Fatalf("restart policy = %q", spec.RestartPolicy())
	}
	if spec.RestartBackoffValue() != 2*time.Second || spec.RestartMaxBackoffValue() != 5*time.Second {
		t.Fatalf("restart backoff = %v/%v", spec.RestartBackoffValue(), spec.RestartMaxBackoffValue())
	}
	if spec.RestartDelay(0) != 2*time.Second || spec.RestartDelay(1) != 4*time.Second || spec.RestartDelay(2) != 5*time.Second {
		t.Fatalf("restart delays = %v/%v/%v", spec.RestartDelay(0), spec.RestartDelay(1), spec.RestartDelay(2))
	}
	if cfg.Sandbox.Python != "python3" || cfg.Sandbox.Network != SandboxNetworkNone ||
		cfg.Sandbox.MemoryBytes != 134217728 || cfg.Sandbox.NanoCPUs != 250000000 ||
		cfg.Sandbox.PIDsLimit != 64 || cfg.Sandbox.Timeout.Std() != 5*time.Second {
		t.Fatalf("sandbox = %+v", cfg.Sandbox)
	}
	if !strings.HasSuffix(cfg.Sandbox.WorkspaceRoot, "sandbox-data") {
		t.Fatalf("sandbox workspace root = %q", cfg.Sandbox.WorkspaceRoot)
	}
	if !spec.ShouldRestart(true) || spec.ShouldRestart(false) {
		t.Fatal("on-failure policy is wrong")
	}
	hash := spec.Hash()
	if len(hash) != 64 {
		t.Fatalf("hash = %q", hash)
	}
	spec.Command = append(spec.Command, "--changed")
	if spec.Hash() == hash {
		t.Fatal("hash did not change with command")
	}
	spec.Command = spec.Command[:len(spec.Command)-1]
	spec.Restart = RestartAlways
	if spec.Hash() == hash {
		t.Fatal("hash did not change with restart policy")
	}
}

func TestResolveTokenFileAndAppRoots(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "runner_token")
	if err := os.WriteFile(tokenPath, []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appsRoot := filepath.Join(dir, "apps")
	if err := os.MkdirAll(appsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "runner.yaml")
	body := `
runner_id: "host-1"
server: "http://127.0.0.1:3520"
token_file: "./runner_token"
app_roots:
  - "./apps"
specs:
  - name: "counter"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "` + strings.ReplaceAll(appsRoot, "\\", "/") + `"
`
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	cfg, err := LoadConfig("runner.yaml")
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if len(cfg.AppRoots) != 1 || cfg.AppRoots[0] != appsRoot {
		t.Fatalf("app roots = %v, want %q", cfg.AppRoots, appsRoot)
	}
	if err := cfg.ResolveToken(); err != nil {
		t.Fatalf("ResolveToken() error = %v", err)
	}
	if cfg.Token != "file-token" {
		t.Fatalf("token = %q", cfg.Token)
	}
}

func TestLoadConfigRejectsMissingTokenAndDuplicateSpecs(t *testing.T) {
	cwd := t.TempDir()
	cwdYAML := strings.ReplaceAll(cwd, "\\", "/")
	base := `
server: "http://127.0.0.1:3520"
specs:
  - name: "counter"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "` + cwdYAML + `"
`
	cfg, err := LoadConfig(writeRunnerConfig(t, base))
	if err != nil {
		t.Fatalf("LoadConfig() without token error = %v", err)
	}
	if _, err := NewRunner(cfg, nil); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("missing token error = %v", err)
	}
	duplicate := base + `
  - name: "counter"
    kind: "runtime"
    command: ["python", "runtime.py"]
    cwd: "` + cwdYAML + `"
`
	if _, err := LoadConfig(writeRunnerConfig(t, "token: token\n"+duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate error = %v", err)
	}
	invalidRestart := base + `
    restart: "sometimes"
`
	if _, err := LoadConfig(writeRunnerConfig(t, "token: token\n"+invalidRestart)); err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("invalid restart error = %v", err)
	}
	invalidBackoff := base + `
    restart_backoff: "5s"
    restart_max_backoff: "1s"
`
	if _, err := LoadConfig(writeRunnerConfig(t, "token: token\n"+invalidBackoff)); err == nil || !strings.Contains(err.Error(), "restart_max_backoff") {
		t.Fatalf("invalid backoff error = %v", err)
	}
	invalidSandbox := base + `
sandbox:
  network: "bridge"
`
	if _, err := LoadConfig(writeRunnerConfig(t, "token: token\n"+invalidSandbox)); err == nil || !strings.Contains(err.Error(), "sandbox.network") {
		t.Fatalf("invalid sandbox network error = %v", err)
	}
}

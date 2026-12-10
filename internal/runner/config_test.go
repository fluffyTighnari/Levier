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
server: "http://127.0.0.1:8080"
token: "runner-token"
interval: "1s"
specs:
  - name: "counter"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "`+strings.ReplaceAll(cwd, "\\", "/")+`"
    env:
      LEVIER_SERVER: "http://127.0.0.1:8080"
    stop_timeout: "3s"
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
	hash := spec.Hash()
	if len(hash) != 64 {
		t.Fatalf("hash = %q", hash)
	}
	spec.Command = append(spec.Command, "--changed")
	if spec.Hash() == hash {
		t.Fatal("hash did not change with command")
	}
}

func TestLoadConfigRejectsMissingTokenAndDuplicateSpecs(t *testing.T) {
	cwd := t.TempDir()
	cwdYAML := strings.ReplaceAll(cwd, "\\", "/")
	base := `
server: "http://127.0.0.1:8080"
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
}

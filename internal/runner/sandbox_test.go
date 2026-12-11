// Levier — internal/runner
//
// One-off sandbox execution tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

func testSandboxWorkspace(t *testing.T) (*workspace.Manager, SandboxConfig) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		python, err = exec.LookPath("python3")
	}
	if err != nil {
		t.Skip("python is not available for static sandbox checks")
	}
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	return manager, SandboxConfig{
		Python:      python,
		Network:     SandboxNetworkNone,
		MemoryBytes: 256 << 20,
		NanoCPUs:    500_000_000,
		PIDsLimit:   128,
		Timeout:     Duration(10 * time.Second),
	}
}

func sandboxSnapshot(t *testing.T, manager *workspace.Manager, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		if _, err := manager.WriteFile("demo", name, content, ""); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}
	snapshot, err := manager.Snapshot("demo")
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	return snapshot.Hash
}

func sandboxTask(hash string, request runnerstore.SandboxRequest) runnerstore.SandboxTask {
	return runnerstore.SandboxTask{
		TaskID:     "sbx_test",
		RevisionID: "rev_test",
		SourceHash: hash,
		Request:    request,
	}
}

func TestSandboxStaticPython(t *testing.T) {
	manager, cfg := testSandboxWorkspace(t)
	executor := newSandboxExecutor(manager, cfg)

	goodHash := sandboxSnapshot(t, manager, map[string]string{
		"app.py": "def add(a, b):\n    return a + b\n",
	})
	good := executor.Run(context.Background(), sandboxTask(goodHash, runnerstore.SandboxRequest{Mode: "static"}))
	if good.Mode != SandboxModeStatic || good.ExitCode == nil || *good.ExitCode != 0 || good.Error != "" {
		t.Fatalf("good result = %+v", good)
	}

	// Replace the workspace and snapshot a syntax error.
	read, err := manager.ReadFile("demo", "app.py")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if _, err := manager.WriteFile("demo", "app.py", "def broken(:\n", read.Hash); err != nil {
		t.Fatalf("WriteFile(broken) error = %v", err)
	}
	badSnapshot, err := manager.Snapshot("demo")
	if err != nil {
		t.Fatalf("Snapshot(broken) error = %v", err)
	}
	bad := executor.Run(context.Background(), sandboxTask(badSnapshot.Hash, runnerstore.SandboxRequest{Mode: "static"}))
	if bad.Mode != SandboxModeStatic || bad.ExitCode == nil || *bad.ExitCode == 0 {
		t.Fatalf("bad result = %+v", bad)
	}
	if !strings.Contains(bad.Logs, "SyntaxError") {
		t.Fatalf("bad logs = %q", bad.Logs)
	}

	unsupportedManager, unsupportedCfg := testSandboxWorkspace(t)
	unsupportedExecutor := newSandboxExecutor(unsupportedManager, unsupportedCfg)
	unsupportedHash := sandboxSnapshot(t, unsupportedManager, map[string]string{"main.js": "console.log(1)\n"})
	unsupported := unsupportedExecutor.Run(context.Background(), sandboxTask(unsupportedHash, runnerstore.SandboxRequest{Mode: "static"}))
	if unsupported.Mode != SandboxModeUnsupported || unsupported.ExitCode != nil {
		t.Fatalf("unsupported result = %+v", unsupported)
	}

	missing := executor.Run(context.Background(), sandboxTask(strings.Repeat("f", 64), runnerstore.SandboxRequest{Mode: "static"}))
	if missing.Error == "" {
		t.Fatalf("missing revision result = %+v", missing)
	}
}

func TestSandboxDockerUnavailableFallsBackToStatic(t *testing.T) {
	manager, cfg := testSandboxWorkspace(t)
	executor := newSandboxExecutor(manager, cfg)
	executor.dockerBin = "levier-no-such-docker"
	hash := sandboxSnapshot(t, manager, map[string]string{
		"app.py": "VALUE = 1\n",
	})
	result := executor.Run(context.Background(), sandboxTask(hash, runnerstore.SandboxRequest{
		Mode:    "docker",
		Image:   "python:3.12-slim",
		Command: []string{"python", "-c", "print(1)"},
	}))
	if result.Mode != SandboxModeStatic || result.ExitCode == nil || *result.ExitCode != 0 {
		t.Fatalf("fallback result = %+v", result)
	}
	if !strings.Contains(result.Logs, "docker unavailable; static fallback used") {
		t.Fatalf("fallback logs = %q", result.Logs)
	}
}

func TestSandboxSpec(t *testing.T) {
	request := runnerstore.SandboxRequest{
		Mode:        "docker",
		Image:       "python:3.12-slim",
		Command:     []string{"python", "-c", "print(1)"},
		MemoryBytes: 128 << 20,
		NanoCPUs:    250_000_000,
		PIDsLimit:   64,
	}
	args, err := sandboxDockerArgs("sbx_1", request, "/srv/data/revisions/abc", SandboxConfig{
		MemoryBytes: 256 << 20,
		NanoCPUs:    500_000_000,
		PIDsLimit:   128,
		Network:     SandboxNetworkNone,
	})
	if err != nil {
		t.Fatalf("sandboxDockerArgs() error = %v", err)
	}
	joined := strings.Join(args, " ")
	for _, required := range []string{
		"--network none",
		"--read-only",
		"--user 65534:65534",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--pids-limit 64",
		"--memory 134217728",
		"--cpus 0.25",
		"--tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m",
		"--mount type=bind,source=/srv/data/revisions/abc,target=/workspace,readonly",
		"--workdir /workspace",
		"python:3.12-slim python -c print(1)",
	} {
		if !strings.Contains(joined, required) {
			t.Fatalf("docker args are missing %q:\n%s", required, joined)
		}
	}
	if _, err := sandboxDockerArgs("sbx_1", runnerstore.SandboxRequest{Mode: "docker"}, "/srv", SandboxConfig{}); err == nil {
		t.Fatal("docker args accepted a missing image and command")
	}
}

func TestSandboxE2E(t *testing.T) {
	if os.Getenv("LEVIER_DOCKER") != "1" {
		t.Skip("set LEVIER_DOCKER=1 to run the docker sandbox e2e")
	}
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not available")
	}
	manager, cfg := testSandboxWorkspace(t)
	executor := newSandboxExecutor(manager, cfg)
	hash := sandboxSnapshot(t, manager, map[string]string{
		"app.py": "print('sandbox')\n",
	})
	command := []string{"python", "-c", "import py_compile; py_compile.compile('app.py', cfile='/tmp/app.pyc', doraise=True)"}
	result, ran := executor.runDocker(context.Background(), sandboxTask(hash, runnerstore.SandboxRequest{
		Mode:      "docker",
		Image:     "python:3.12-slim",
		Command:   command,
		TimeoutMS: 120000,
	}))
	if !ran {
		t.Skip("docker daemon is not available")
	}
	if result.Error != "" || result.ExitCode == nil || *result.ExitCode != 0 {
		t.Fatalf("docker result = %+v", result)
	}
}

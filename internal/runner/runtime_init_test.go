// Levier — host-side local Runtime init tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

func TestRunRuntimeInitWritesScaffoldAndLocator(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "my-runtime")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	runner, err := NewRunner(Config{
		RunnerID:     "test-runner",
		Server:       "http://127.0.0.1:3520",
		Token:        "runner-token",
		RuntimeRoots: []string{root},
		Sandbox:      SandboxConfig{WorkspaceRoot: t.TempDir()},
	}, nil)
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}

	result := runner.RunRuntimeInit(t.Context(), runnerstore.RuntimeInitTask{
		TaskID:           "task-1",
		RuntimeName:      "my-runtime",
		ProjectDir:       projectDir,
		Entrypoint:       "runtime.py",
		RequirementsPath: "requirements.txt",
	})
	if result.Error != "" {
		t.Fatalf("RunRuntimeInit() error = %s", result.Error)
	}
	if result.EntrypointPath == "" {
		t.Fatalf("result = %+v", result)
	}
	entrypoint, err := os.ReadFile(filepath.Join(projectDir, "runtime.py"))
	if err != nil {
		t.Fatalf("read runtime.py: %v", err)
	}
	if !strings.Contains(string(entrypoint), "async def run") {
		t.Fatalf("runtime.py = %s", entrypoint)
	}
	readme, err := os.ReadFile(filepath.Join(projectDir, "RUNTIME_GUIDE.md"))
	if err != nil {
		t.Fatalf("read RUNTIME_GUIDE.md: %v", err)
	}
	for _, want := range []string{"Levier Runtime 快速指南", "能力（Capabilities）", "runtime.py", "levier_runtime.react"} {
		if !strings.Contains(string(readme), want) {
			t.Fatalf("RUNTIME_GUIDE.md missing %q: %s", want, readme)
		}
	}
	locator, err := os.ReadFile(filepath.Join(projectDir, ".levier-runtime.json"))
	if err != nil {
		t.Fatalf("read locator: %v", err)
	}
	if !strings.Contains(string(locator), `"runtime_name": "my-runtime"`) ||
		!strings.Contains(string(locator), `"entrypoint": "runtime.py"`) {
		t.Fatalf("locator = %s", locator)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".venv")); !os.IsNotExist(err) {
		t.Fatalf(".venv should not exist, err = %v", err)
	}

	// A second run must not overwrite the entrypoint or an edited guide.
	if err := os.WriteFile(filepath.Join(projectDir, "runtime.py"), []byte("# edited\n"), 0o644); err != nil {
		t.Fatalf("edit runtime.py: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "RUNTIME_GUIDE.md"), []byte("# custom readme\n"), 0o644); err != nil {
		t.Fatalf("edit RUNTIME_GUIDE.md: %v", err)
	}
	result = runner.RunRuntimeInit(t.Context(), runnerstore.RuntimeInitTask{
		TaskID:      "task-2",
		RuntimeName: "my-runtime",
		ProjectDir:  projectDir,
		Entrypoint:  "runtime.py",
	})
	if result.Error != "" {
		t.Fatalf("second RunRuntimeInit() error = %s", result.Error)
	}
	entrypoint, err = os.ReadFile(filepath.Join(projectDir, "runtime.py"))
	if err != nil || string(entrypoint) != "# edited\n" {
		t.Fatalf("runtime.py was overwritten: %q, %v", entrypoint, err)
	}
	readme, err = os.ReadFile(filepath.Join(projectDir, "RUNTIME_GUIDE.md"))
	if err != nil || string(readme) != "# custom readme\n" {
		t.Fatalf("RUNTIME_GUIDE.md was overwritten: %q, %v", readme, err)
	}
}

func TestRunRuntimeInitRejectsOutsideRuntimeRoots(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	runner, err := NewRunner(Config{
		RunnerID:     "test-runner",
		Server:       "http://127.0.0.1:3520",
		Token:        "runner-token",
		RuntimeRoots: []string{root},
		Sandbox:      SandboxConfig{WorkspaceRoot: t.TempDir()},
	}, nil)
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	result := runner.RunRuntimeInit(t.Context(), runnerstore.RuntimeInitTask{
		TaskID:      "task-1",
		RuntimeName: "my-runtime",
		ProjectDir:  outside,
		Entrypoint:  "runtime.py",
	})
	if !strings.Contains(result.Error, "outside runtime_roots") {
		t.Fatalf("outside result = %+v", result)
	}
}

// Levier — host-side App init tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

func TestRunAppInitWritesOnlyProjectMetadataAndCredentials(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "my-app")
	if err := os.MkdirAll(filepath.Join(projectDir, ".levier"), 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".levier", ".gitignore"), []byte("node_modules\n"), 0o600); err != nil {
		t.Fatalf("seed gitignore: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/runner/test-runner/app-init/task-1/identity" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(AppInitIdentity{
			AppID: "app_1", AppName: "my-app", APIKey: "secret-key",
		})
	}))
	defer server.Close()

	runner, err := NewRunner(Config{
		RunnerID: "test-runner",
		Server:   server.URL,
		Token:    "runner-token",
		AppRoots: []string{root},
		Sandbox:  SandboxConfig{WorkspaceRoot: t.TempDir()},
	}, nil)
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}

	result := runner.RunAppInit(t.Context(), runnerstore.AppInitTask{
		TaskID: "task-1", AppName: "my-app", ProjectDir: projectDir,
		RuntimeName: "echo1", MCPRefs: "github",
	})
	if result.Error != "" {
		t.Fatalf("RunAppInit() error = %s", result.Error)
	}
	if result.CredentialsPath == "" || result.ProjectConfigPath == "" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "app.py")); !os.IsNotExist(err) {
		t.Fatalf("app.py should not be written, err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "README.md")); !os.IsNotExist(err) {
		t.Fatalf("README.md should not be written, err = %v", err)
	}
	guide, err := os.ReadFile(filepath.Join(projectDir, "APP_GUIDE.md"))
	if err != nil {
		t.Fatalf("read APP_GUIDE.md: %v", err)
	}
	if !strings.Contains(string(guide), "Levier App 快速指南") ||
		!strings.Contains(string(guide), "my-app") ||
		!strings.Contains(string(guide), ".levier/credentials.json") ||
		strings.Contains(string(guide), "{{") {
		t.Fatalf("APP_GUIDE.md = %s", guide)
	}
	credentials, err := os.ReadFile(filepath.Join(projectDir, ".levier", "credentials.json"))
	if err != nil {
		t.Fatalf("read credentials: %v", err)
	}
	if !strings.Contains(string(credentials), "secret-key") || !strings.Contains(string(credentials), "app_1") {
		t.Fatalf("credentials = %s", credentials)
	}
	projectConfig, err := os.ReadFile(filepath.Join(projectDir, ".levier.json"))
	if err != nil {
		t.Fatalf("read project config: %v", err)
	}
	if !strings.Contains(string(projectConfig), `"runtime": "echo1"`) ||
		!strings.Contains(string(projectConfig), `"mcp_refs": "github"`) ||
		!strings.Contains(string(projectConfig), `"app_id": "app_1"`) ||
		!strings.Contains(string(projectConfig), `"credentials": ".levier/credentials.json"`) {
		t.Fatalf("project config = %s", projectConfig)
	}
	gitignore, err := os.ReadFile(filepath.Join(projectDir, ".levier", ".gitignore"))
	if err != nil || !strings.Contains(string(gitignore), "credentials.json") ||
		!strings.Contains(string(gitignore), "node_modules") {
		t.Fatalf("gitignore = %q, %v", gitignore, err)
	}
}

func TestExampleRunnerConfigLoads(t *testing.T) {
	cfg, err := LoadConfig("../../runner.example.yaml")
	if err != nil {
		t.Fatalf("LoadConfig(runner.example.yaml) error = %v", err)
	}
	if len(cfg.Specs) < 2 {
		t.Fatalf("specs = %d, want at least 2", len(cfg.Specs))
	}
	if len(cfg.AppRoots) != 0 || len(cfg.RuntimeRoots) != 0 {
		t.Fatalf("example should not require allowlist roots: %v %v", cfg.AppRoots, cfg.RuntimeRoots)
	}
}

func TestResolveProjectDirWithoutRootsAllowsAnyExistingDirectory(t *testing.T) {
	projectDir := t.TempDir()
	runner := &Runner{}
	resolved, err := runner.resolveProjectDir(projectDir, nil, "app_roots")
	if err != nil {
		t.Fatalf("resolveProjectDir() error = %v", err)
	}
	expected, err := filepath.EvalSymlinks(projectDir)
	if err != nil {
		t.Fatalf("resolve expected path: %v", err)
	}
	if resolved != expected {
		t.Fatalf("resolved = %q, want %q", resolved, expected)
	}
}

func TestRunAppInitRejectsOutsideRootAndExistingConfig(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	runner, err := NewRunner(Config{
		RunnerID: "test-runner",
		Server:   "http://127.0.0.1:1",
		Token:    "runner-token",
		AppRoots: []string{root},
		Sandbox:  SandboxConfig{WorkspaceRoot: t.TempDir()},
	}, nil)
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	result := runner.RunAppInit(t.Context(), runnerstore.AppInitTask{
		TaskID: "task-1", AppName: "my-app", ProjectDir: outside,
	})
	if !strings.Contains(result.Error, "outside app_roots") {
		t.Fatalf("outside result = %+v", result)
	}

	projectDir := filepath.Join(root, "my-app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	result = runner.RunAppInit(t.Context(), runnerstore.AppInitTask{
		TaskID: "task-1", AppName: "my-app", ProjectDir: projectDir,
	})
	if !strings.Contains(result.Error, "already exists") {
		t.Fatalf("existing config result = %+v", result)
	}
}

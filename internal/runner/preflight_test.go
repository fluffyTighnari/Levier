// Levier - host-side App spec preflight tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAppProject(t *testing.T, appID, appName, server string) string {
	t.Helper()
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".levier"), 0o700); err != nil {
		t.Fatalf("mkdir .levier: %v", err)
	}
	credentials := map[string]any{
		"credential_version": 1,
		"app_id":             appID,
		"app_name":           appName,
		"api_key":            "test-key",
		"server":             server,
	}
	encoded, err := json.Marshal(credentials)
	if err != nil {
		t.Fatalf("marshal credentials: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".levier", "credentials.json"), encoded, 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	locator := map[string]any{
		"app_id":      appID,
		"app_name":    appName,
		"credentials": ".levier/credentials.json",
		"server":      server,
	}
	encoded, err = json.Marshal(locator)
	if err != nil {
		t.Fatalf("marshal locator: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), encoded, 0o600); err != nil {
		t.Fatalf("write locator: %v", err)
	}
	return projectDir
}

func TestPrepareAppSpecReadsNonSecretLocator(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter-agent", "http://localhost:3520/")
	spec := Spec{Name: "counter", Kind: KindApp, Cwd: projectDir}
	if err := prepareAppSpec(&spec, "http://127.0.0.1:3520"); err != nil {
		t.Fatalf("prepareAppSpec() error = %v", err)
	}
	if spec.AppID != "app_1" || spec.AppName != "counter-agent" {
		t.Fatalf("spec binding = %+v", spec)
	}
	if spec.AppServer != "http://127.0.0.1:3520" {
		t.Fatalf("AppServer = %q", spec.AppServer)
	}
}

func TestPrepareAppSpecRejectsMissingProject(t *testing.T) {
	spec := Spec{Name: "counter", Kind: KindApp, Cwd: t.TempDir()}
	err := prepareAppSpec(&spec, "http://127.0.0.1:3520")
	if err == nil || !strings.Contains(err.Error(), ".levier.json") {
		t.Fatalf("error = %v", err)
	}
	if spec.PreflightError != "" {
		t.Fatalf("prepareAppSpec should not set PreflightError itself: %+v", spec)
	}
}

func TestPrepareAppSpecRejectsServerMismatch(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter-agent", "http://127.0.0.1:8080")
	spec := Spec{Name: "counter", Kind: KindApp, Cwd: projectDir}
	err := prepareAppSpec(&spec, "http://127.0.0.1:3520")
	if err == nil || !strings.Contains(err.Error(), "runner server") {
		t.Fatalf("error = %v", err)
	}
	if spec.AppID != "app_1" {
		t.Fatalf("app id should remain visible for diagnostics: %+v", spec)
	}
}

func TestPrepareAppSpecRejectsBrokenProjects(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(t *testing.T, projectDir string)
		wantErr string
	}{
		{
			name: "missing credentials path",
			mutate: func(t *testing.T, projectDir string) {
				writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
					"app_id": "app_1", "app_name": "counter", "server": "http://127.0.0.1:3520",
				})
			},
			wantErr: "no credentials path",
		},
		{
			name: "missing credentials file",
			mutate: func(t *testing.T, projectDir string) {
				writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
					"app_id": "app_1", "app_name": "counter",
					"credentials": ".levier/missing.json", "server": "http://127.0.0.1:3520",
				})
			},
			wantErr: "read App credentials",
		},
		{
			name: "app id mismatch",
			mutate: func(t *testing.T, projectDir string) {
				writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
					"app_id": "app_other", "app_name": "counter",
					"credentials": ".levier/credentials.json", "server": "http://127.0.0.1:3520",
				})
			},
			wantErr: "does not match credentials app_id",
		},
		{
			name: "locator and credentials server mismatch",
			mutate: func(t *testing.T, projectDir string) {
				writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
					"app_id": "app_1", "app_name": "counter",
					"credentials": ".levier/credentials.json", "server": "http://127.0.0.1:8080",
				})
			},
			wantErr: "does not match credentials server",
		},
		{
			name: "missing server",
			mutate: func(t *testing.T, projectDir string) {
				writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
					"app_id": "app_1", "app_name": "counter",
					"credentials": ".levier/credentials.json",
				})
				writeJSON(t, filepath.Join(projectDir, ".levier", "credentials.json"), map[string]any{
					"app_id": "app_1", "app_name": "counter", "api_key": "test-key",
				})
			},
			wantErr: "do not contain a server",
		},
		{
			name: "invalid locator json",
			mutate: func(t *testing.T, projectDir string) {
				if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "parse .levier.json",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			projectDir := writeAppProject(t, "app_1", "counter", "http://127.0.0.1:3520")
			test.mutate(t, projectDir)
			spec := Spec{Name: "counter", Kind: KindApp, Cwd: projectDir}
			err := prepareAppSpec(&spec, "http://127.0.0.1:3520")
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want contains %q", err, test.wantErr)
			}
		})
	}
}

func TestPrepareAppSpecAcceptsLegacyLocatorWithoutAppID(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter", "http://127.0.0.1:3520")
	writeJSON(t, filepath.Join(projectDir, ".levier.json"), map[string]any{
		"app_name":    "counter",
		"credentials": ".levier/credentials.json",
		"server":      "http://127.0.0.1:3520",
	})
	spec := Spec{Name: "counter", Kind: KindApp, Cwd: projectDir}
	if err := prepareAppSpec(&spec, "http://127.0.0.1:3520"); err != nil {
		t.Fatalf("prepareAppSpec() error = %v", err)
	}
	if spec.AppID != "app_1" {
		t.Fatalf("AppID = %q", spec.AppID)
	}
}

func TestPrepareProcessSpecDoesNotRequireLocator(t *testing.T) {
	spec := Spec{Name: "worker", Kind: KindProcess, Cwd: t.TempDir()}
	if err := prepareAppSpec(&spec, "http://127.0.0.1:3520"); err != nil {
		t.Fatalf("prepareAppSpec() error = %v", err)
	}
	if spec.AppID != "" || spec.AppName != "" || spec.AppServer != "" {
		t.Fatalf("process spec got App binding: %+v", spec)
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %s: %v", path, err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLoadConfigBlocksUninitializedAppButLoads(t *testing.T) {
	projectDir := t.TempDir()
	path := writeRunnerConfig(t, `
server: "http://127.0.0.1:3520"
token: "token"
specs:
  - name: "counter"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "`+strings.ReplaceAll(projectDir, "\\", "/")+`"
  - name: "worker"
    kind: "process"
    command: ["python", "worker.py"]
    cwd: "`+strings.ReplaceAll(projectDir, "\\", "/")+`"
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.Specs[0].PreflightError == "" {
		t.Fatal("uninitialized app should be blocked by preflight")
	}
	if cfg.Specs[1].PreflightError != "" || cfg.Specs[1].Kind != KindProcess {
		t.Fatalf("process spec = %+v", cfg.Specs[1])
	}
}

func TestLoadConfigRejectsDuplicateAppID(t *testing.T) {
	first := writeAppProject(t, "app_same", "counter", "http://127.0.0.1:3520")
	second := writeAppProject(t, "app_same", "counter-copy", "http://127.0.0.1:3520")
	path := writeRunnerConfig(t, `
server: "http://127.0.0.1:3520"
token: "token"
specs:
  - name: "first"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "`+strings.ReplaceAll(first, "\\", "/")+`"
  - name: "second"
    kind: "app"
    command: ["python", "app.py"]
    cwd: "`+strings.ReplaceAll(second, "\\", "/")+`"
`)
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "both reference App app_same") {
		t.Fatalf("error = %v", err)
	}
}

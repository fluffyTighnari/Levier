// Levier — host-side App project initialization.
//
// A runner may write only project locators, credentials, and the static App
// guide. It never writes app.py, requirements, a virtual environment, or any
// executable code.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/appproject"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// RunAppInit executes one claimed App init task. It returns a bounded result
// for the control plane; the caller reports it through CompleteAppInitTask.
func (r *Runner) RunAppInit(ctx context.Context, task runnerstore.AppInitTask) runnerstore.AppInitResult {
	projectDir, err := r.resolveAppProjectDir(task.ProjectDir)
	if err != nil {
		return runnerstore.AppInitResult{Error: err.Error()}
	}
	projectConfigPath := filepath.Join(projectDir, ".levier.json")
	credentialsDir := filepath.Join(projectDir, ".levier")
	credentialsPath := filepath.Join(credentialsDir, "credentials.json")
	if _, err := os.Stat(projectConfigPath); err == nil {
		return runnerstore.AppInitResult{Error: ".levier.json already exists; refusing to overwrite"}
	} else if !os.IsNotExist(err) {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("stat .levier.json: %v", err)}
	}
	if _, err := os.Stat(credentialsPath); err == nil {
		return runnerstore.AppInitResult{Error: ".levier/credentials.json already exists; refusing to overwrite"}
	} else if !os.IsNotExist(err) {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("stat credentials: %v", err)}
	}

	identity, err := r.client.AppInitIdentity(ctx, r.cfg.RunnerID, task.TaskID)
	if err != nil {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("request App identity: %v", err)}
	}
	if strings.TrimSpace(identity.AppID) == "" || strings.TrimSpace(identity.APIKey) == "" {
		return runnerstore.AppInitResult{Error: "control plane returned an empty App identity"}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	credentials := map[string]any{
		"credential_version": 1,
		"app_id":             identity.AppID,
		"app_name":           identity.AppName,
		"api_key":            identity.APIKey,
		"server":             strings.TrimRight(strings.TrimSpace(r.cfg.Server), "/"),
		"created_at":         now,
		"updated_at":         now,
	}
	projectConfig := map[string]any{
		"app_id":      identity.AppID,
		"app_name":    identity.AppName,
		"credentials": filepath.ToSlash(filepath.Join(".levier", "credentials.json")),
		"server":      strings.TrimRight(strings.TrimSpace(r.cfg.Server), "/"),
		"runtime":     task.RuntimeName,
		"mcp_refs":    task.MCPRefs,
	}

	if info, err := os.Lstat(credentialsDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return runnerstore.AppInitResult{Error: ".levier exists but is not a real directory"}
		}
	} else if !os.IsNotExist(err) {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("stat .levier: %v", err)}
	}
	if err := os.MkdirAll(credentialsDir, 0o700); err != nil {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("create .levier directory: %v", err)}
	}
	guidePath := filepath.Join(projectDir, appproject.GuideFilename)
	if _, err := os.Stat(guidePath); os.IsNotExist(err) {
		if err := os.WriteFile(guidePath, []byte(appproject.GuideFor(identity.AppName, ".levier/credentials.json")), 0o644); err != nil {
			return runnerstore.AppInitResult{Error: fmt.Sprintf("write %s: %v", appproject.GuideFilename, err)}
		}
	} else if err != nil {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("stat %s: %v", appproject.GuideFilename, err)}
	}
	gitignorePath := filepath.Join(credentialsDir, ".gitignore")
	gitignore, err := os.ReadFile(gitignorePath)
	switch {
	case os.IsNotExist(err):
		if err := writePrivateFile(gitignorePath, []byte("credentials.json\n"), 0o600); err != nil {
			return runnerstore.AppInitResult{Error: fmt.Sprintf("write .levier/.gitignore: %v", err)}
		}
	case err != nil:
		return runnerstore.AppInitResult{Error: fmt.Sprintf("read .levier/.gitignore: %v", err)}
	case !strings.Contains(string(gitignore), "credentials.json"):
		updated := append(append([]byte{}, gitignore...), []byte("\ncredentials.json\n")...)
		if err := os.WriteFile(gitignorePath, updated, 0o600); err != nil {
			return runnerstore.AppInitResult{Error: fmt.Sprintf("update .levier/.gitignore: %v", err)}
		}
	}
	if err := writeJSONFile(credentialsPath, credentials); err != nil {
		return runnerstore.AppInitResult{Error: fmt.Sprintf("write credentials: %v", err)}
	}
	if err := writeJSONFile(projectConfigPath, projectConfig); err != nil {
		_ = os.Remove(credentialsPath)
		return runnerstore.AppInitResult{
			CredentialsPath: filepath.ToSlash(credentialsPath),
			Error:           fmt.Sprintf("write .levier.json: %v", err),
		}
	}
	if r.manager != nil {
		r.manager.RecheckBlocked()
	}
	return runnerstore.AppInitResult{
		CredentialsPath:   filepath.ToSlash(credentialsPath),
		ProjectConfigPath: filepath.ToSlash(projectConfigPath),
	}
}

func (r *Runner) resolveAppProjectDir(raw string) (string, error) {
	return r.resolveProjectDir(raw, r.cfg.AppRoots, "app_roots")
}

func (r *Runner) resolveProjectDir(raw string, roots []string, label string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("project_dir is required")
	}
	projectDir, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolve project_dir: %w", err)
	}
	projectDir, err = filepath.EvalSymlinks(projectDir)
	if err != nil {
		return "", fmt.Errorf("resolve project_dir symlinks: %w", err)
	}
	info, err := os.Stat(projectDir)
	if err != nil {
		return "", fmt.Errorf("stat project_dir: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project_dir is not a directory")
	}
	// Roots are an optional hardening layer for shared hosts. When the
	// operator does not configure them, the Console may initialize any
	// existing directory that the runner's OS user can access.
	if len(roots) == 0 {
		return projectDir, nil
	}
	for _, root := range roots {
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(resolvedRoot, projectDir)
		if err != nil {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return projectDir, nil
	}
	return "", fmt.Errorf("project_dir is outside %s", label)
}

func writeJSONFile(path string, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return writePrivateFile(path, encoded, 0o600)
}

func writePrivateFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".levier-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

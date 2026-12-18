// Levier — host-side local Runtime initialization.
//
// A runner may create a runtime.py scaffold, a host virtual environment, and a
// locator file in an existing project directory. It never edits runner.yaml;
// the operator approves the generated spec locally.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

const maxRuntimeInitOutput = 64 << 10

// RunRuntimeInit executes one claimed host Runtime init task.
func (r *Runner) RunRuntimeInit(ctx context.Context, task runnerstore.RuntimeInitTask) runnerstore.RuntimeInitResult {
	projectDir, err := r.resolveProjectDir(task.ProjectDir, r.cfg.RuntimeRoots, "runtime_roots")
	if err != nil {
		return runnerstore.RuntimeInitResult{Error: err.Error()}
	}
	entrypoint, err := safeRelativePath(task.Entrypoint, "runtime.py")
	if err != nil {
		return runnerstore.RuntimeInitResult{Error: err.Error()}
	}
	entrypointPath := filepath.Join(projectDir, entrypoint)
	if err := ensureInside(projectDir, entrypointPath); err != nil {
		return runnerstore.RuntimeInitResult{Error: err.Error()}
	}

	var output strings.Builder
	if _, err := os.Stat(entrypointPath); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
			return runnerstore.RuntimeInitResult{Error: fmt.Sprintf("create entrypoint directory: %v", err)}
		}
		if err := ensureResolvedInside(projectDir, filepath.Dir(entrypointPath)); err != nil {
			return runnerstore.RuntimeInitResult{Error: err.Error()}
		}
		if err := os.WriteFile(entrypointPath, []byte(runtimeproject.PythonTemplate), 0o644); err != nil {
			return runnerstore.RuntimeInitResult{Error: fmt.Sprintf("write %s: %v", entrypoint, err)}
		}
		fmt.Fprintf(&output, "created %s\n", filepath.ToSlash(entrypoint))
	} else if err != nil {
		return runnerstore.RuntimeInitResult{Error: fmt.Sprintf("stat %s: %v", entrypoint, err)}
	} else {
		fmt.Fprintf(&output, "%s already exists; left unchanged\n", filepath.ToSlash(entrypoint))
	}

	guidePath := filepath.Join(projectDir, runtimeproject.GuideFilename)
	if _, err := os.Stat(guidePath); os.IsNotExist(err) {
		if err := os.WriteFile(guidePath, []byte(runtimeproject.GuideFor(filepath.ToSlash(entrypoint))), 0o644); err != nil {
			return runnerstore.RuntimeInitResult{Error: fmt.Sprintf("write %s: %v", runtimeproject.GuideFilename, err)}
		}
		fmt.Fprintf(&output, "created %s\n", runtimeproject.GuideFilename)
	} else if err != nil {
		return runnerstore.RuntimeInitResult{Error: fmt.Sprintf("stat %s: %v", runtimeproject.GuideFilename, err)}
	} else {
		fmt.Fprintf(&output, "%s already exists; left unchanged\n", runtimeproject.GuideFilename)
	}

	requirements, err := safeRelativePath(task.RequirementsPath, "requirements.txt")
	if err != nil {
		return runnerstore.RuntimeInitResult{
			EntrypointPath: filepath.ToSlash(entrypointPath),
			Output:         truncateRuntimeInitOutput(output.String()),
			Error:          err.Error(),
		}
	}
	requirementsPath := filepath.Join(projectDir, requirements)
	if err := ensureInside(projectDir, requirementsPath); err != nil {
		return runnerstore.RuntimeInitResult{
			EntrypointPath: filepath.ToSlash(entrypointPath),
			Output:         truncateRuntimeInitOutput(output.String()),
			Error:          err.Error(),
		}
	}

	result := runnerstore.RuntimeInitResult{EntrypointPath: filepath.ToSlash(entrypointPath)}
	if task.CreateVenv {
		if err := r.createHostVenv(ctx, projectDir, requirementsPath, task.RecreateVenv, &output, &result); err != nil {
			result.Output = truncateRuntimeInitOutput(output.String())
			result.Error = err.Error()
			return result
		}
	}

	locatorPath := filepath.Join(projectDir, ".levier-runtime.json")
	if _, err := os.Stat(locatorPath); os.IsNotExist(err) {
		locator := map[string]any{
			"runtime_name": task.RuntimeName,
			"entrypoint":   filepath.ToSlash(entrypoint),
			"server":       strings.TrimRight(strings.TrimSpace(r.cfg.Server), "/"),
			"created_at":   time.Now().UTC().Format(time.RFC3339),
		}
		if result.VenvPath != "" {
			locator["venv"] = result.VenvPath
			locator["python"] = result.PythonPath
		}
		if err := writeJSONFile(locatorPath, locator); err != nil {
			result.Output = truncateRuntimeInitOutput(output.String())
			result.Error = fmt.Sprintf("write .levier-runtime.json: %v", err)
			return result
		}
		fmt.Fprintf(&output, "created .levier-runtime.json\n")
	} else if err != nil {
		result.Output = truncateRuntimeInitOutput(output.String())
		result.Error = fmt.Sprintf("stat .levier-runtime.json: %v", err)
		return result
	} else {
		fmt.Fprintf(&output, ".levier-runtime.json already exists; left unchanged\n")
	}

	result.Output = truncateRuntimeInitOutput(output.String())
	return result
}

func (r *Runner) createHostVenv(ctx context.Context, projectDir, requirementsPath string, recreate bool, output *strings.Builder, result *runnerstore.RuntimeInitResult) error {
	venvDir := filepath.Join(projectDir, ".venv")
	if info, err := os.Lstat(venvDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf(".venv exists but is not a real directory")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat .venv: %v", err)
	}
	python, err := r.hostPython()
	if err != nil {
		return err
	}
	commandCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	args := []string{"-m", "venv"}
	if recreate {
		args = append(args, "--clear")
	}
	args = append(args, "--system-site-packages", ".venv")
	commandOutput, err := runHostCommand(commandCtx, projectDir, python, args...)
	output.WriteString(commandOutput)
	if err != nil {
		return fmt.Errorf("create .venv: %w", err)
	}
	venvPython := hostVenvPython(venvDir)
	result.VenvPath = filepath.ToSlash(venvDir)
	result.PythonPath = filepath.ToSlash(venvPython)

	if info, err := os.Stat(requirementsPath); err == nil {
		if info.IsDir() {
			return fmt.Errorf("requirements path is a directory: %s", filepath.ToSlash(requirementsPath))
		}
		if err := ensureResolvedInside(projectDir, requirementsPath); err != nil {
			return err
		}
		commandOutput, err = runHostCommand(commandCtx, projectDir, venvPython,
			"-m", "pip", "install", "--disable-pip-version-check", "-r", requirementsPath)
		output.WriteString(commandOutput)
		if err != nil {
			return fmt.Errorf("install requirements: %w", err)
		}
	} else if os.IsNotExist(err) {
		fmt.Fprintf(output, "requirements file not found: %s; skipped dependency install\n", filepath.ToSlash(requirementsPath))
	} else {
		return fmt.Errorf("stat requirements: %v", err)
	}

	verifyOutput, verifyErr := runHostCommand(commandCtx, projectDir, venvPython,
		"-c", "import levier_runtime")
	output.WriteString(verifyOutput)
	if verifyErr != nil {
		fmt.Fprintf(output, "warning: levier_runtime is not importable in .venv; add the Levier runtime SDK to %s\n", filepath.ToSlash(requirementsPath))
	} else {
		fmt.Fprintf(output, "levier_runtime import: ok\n")
	}
	return nil
}

func (r *Runner) hostPython() (string, error) {
	python := strings.TrimSpace(r.cfg.Sandbox.Python)
	if python == "" {
		python = "python"
	}
	path, err := exec.LookPath(python)
	if err != nil {
		return "", fmt.Errorf("host Python %q not found: %w", python, err)
	}
	return path, nil
}

func hostVenvPython(venvDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir, "Scripts", "python.exe")
	}
	return filepath.Join(venvDir, "bin", "python")
}

func runHostCommand(ctx context.Context, dir, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	command.Env = os.Environ()
	output, err := command.CombinedOutput()
	return string(output), err
}

func safeRelativePath(raw, fallback string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = fallback
	}
	if filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" {
		return "", fmt.Errorf("path must be relative: %s", raw)
	}
	clean := filepath.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path must stay inside the project: %s", raw)
	}
	return clean, nil
}

func ensureInside(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes project directory: %s", path)
	}
	return nil
}

func ensureResolvedInside(root, path string) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve project directory: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	return ensureInside(resolvedRoot, resolved)
}

func truncateRuntimeInitOutput(output string) string {
	if len(output) <= maxRuntimeInitOutput {
		return output
	}
	return output[:maxRuntimeInitOutput] + "\n[output truncated]"
}

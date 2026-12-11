// Levier — one-off revision sandbox execution.
//
// The runner prefers Docker with an offline, read-only workspace. When Docker
// is unavailable it falls back to a static Python compile check. A request can
// only select a revision source hash; it never names a host path.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

const (
	SandboxModeAuto        = "auto"
	SandboxModeStatic      = "static"
	SandboxModeDocker      = "docker"
	SandboxModeUnsupported = "unsupported"

	maxSandboxFiles = 100
	maxSandboxLogs  = 64 << 10
)

var sandboxCompileScript = `import os, py_compile, sys, tempfile
target = tempfile.mkdtemp(prefix="levier-static-")
for index, path in enumerate(sys.argv[1:]):
    py_compile.compile(path, cfile=os.path.join(target, str(index) + ".pyc"), doraise=True)
`

type sandboxExecutor struct {
	workspace *workspace.Manager
	cfg       SandboxConfig
	dockerBin string
}

func newSandboxExecutor(manager *workspace.Manager, cfg SandboxConfig) *sandboxExecutor {
	return &sandboxExecutor{workspace: manager, cfg: cfg, dockerBin: "docker"}
}

// Run executes one claimed task and returns a bounded result.
func (e *sandboxExecutor) Run(ctx context.Context, task runnerstore.SandboxTask) runnerstore.SandboxResult {
	mode := strings.ToLower(strings.TrimSpace(task.Request.Mode))
	if mode == "" {
		mode = SandboxModeAuto
	}
	switch mode {
	case SandboxModeStatic:
		return e.runStatic(ctx, task)
	case SandboxModeDocker:
		if result, ran := e.runDocker(ctx, task); ran {
			return result
		}
		result := e.runStatic(ctx, task)
		result.Logs = prependLogLine(result.Logs, "docker unavailable; static fallback used")
		return result
	case SandboxModeAuto:
		if strings.TrimSpace(task.Request.Image) == "" && len(task.Request.Command) == 0 {
			return e.runStatic(ctx, task)
		}
		if result, ran := e.runDocker(ctx, task); ran {
			return result
		}
		result := e.runStatic(ctx, task)
		result.Logs = prependLogLine(result.Logs, "docker unavailable; static fallback used")
		return result
	default:
		return runnerstore.SandboxResult{
			Mode: SandboxModeUnsupported,
			Logs: fmt.Sprintf("unsupported sandbox mode %q", mode),
		}
	}
}

func (e *sandboxExecutor) runDocker(ctx context.Context, task runnerstore.SandboxTask) (runnerstore.SandboxResult, bool) {
	request := task.Request
	image := strings.TrimSpace(request.Image)
	if image == "" || len(request.Command) == 0 {
		return runnerstore.SandboxResult{
			Mode:  SandboxModeDocker,
			Error: "docker mode needs an image and command",
		}, true
	}
	if !e.dockerAvailable(ctx) {
		return runnerstore.SandboxResult{}, false
	}
	snapshotDir, cleanup, err := e.prepareSandboxWorkspace(task.SourceHash)
	if err != nil {
		return runnerstore.SandboxResult{Mode: SandboxModeDocker, Error: err.Error()}, true
	}
	defer cleanup()
	args, err := sandboxDockerArgs(task.TaskID, request, snapshotDir, e.cfg)
	if err != nil {
		return runnerstore.SandboxResult{Mode: SandboxModeDocker, Error: err.Error()}, true
	}
	timeout := e.timeoutFor(request)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := time.Now()
	logs := newLimitedBuffer(maxSandboxLogs)
	command := exec.CommandContext(runCtx, e.dockerBin, args...)
	command.Stdout = logs
	command.Stderr = logs
	command.Env = append(command.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	runErr := command.Run()
	duration := time.Since(started).Milliseconds()
	result := runnerstore.SandboxResult{
		Mode:       SandboxModeDocker,
		Logs:       logs.String(),
		DurationMS: duration,
	}
	if runCtx.Err() == context.DeadlineExceeded {
		e.removeContainer(task.TaskID)
		result.Error = fmt.Sprintf("sandbox timed out after %s", timeout)
		return result, true
	}
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		code := 0
		result.ExitCode = &code
	case errors.As(runErr, &exitErr):
		code := exitErr.ExitCode()
		result.ExitCode = &code
	default:
		// Docker vanished after the availability check. Let the caller fall
		// back to the static check rather than reporting a false test result.
		return runnerstore.SandboxResult{}, false
	}
	return result, true
}

func (e *sandboxExecutor) runStatic(ctx context.Context, task runnerstore.SandboxTask) runnerstore.SandboxResult {
	started := time.Now()
	result := runnerstore.SandboxResult{Mode: SandboxModeStatic}
	snapshot, err := e.workspace.RevisionTree(task.SourceHash)
	if err != nil {
		result.DurationMS = time.Since(started).Milliseconds()
		result.Error = err.Error()
		return result
	}
	pythonFiles := make([]string, 0)
	for _, file := range snapshot.Files {
		if strings.HasSuffix(strings.ToLower(file.Path), ".py") && !file.TooLarge {
			pythonFiles = append(pythonFiles, file.Path)
		}
	}
	if len(pythonFiles) == 0 {
		result.Mode = SandboxModeUnsupported
		result.Logs = "no supported Python files in this revision"
		result.DurationMS = time.Since(started).Milliseconds()
		return result
	}
	if len(pythonFiles) > maxSandboxFiles {
		result.Logs = prependLogLine("", fmt.Sprintf("checking the first %d Python files", maxSandboxFiles))
		pythonFiles = pythonFiles[:maxSandboxFiles]
	}
	snapshotDir, err := e.workspace.RevisionDir(task.SourceHash)
	if err != nil {
		result.DurationMS = time.Since(started).Milliseconds()
		result.Error = err.Error()
		return result
	}
	args := make([]string, 0, len(pythonFiles)+3)
	args = append(args, "-c", sandboxCompileScript)
	for _, name := range pythonFiles {
		args = append(args, filepath.Join(snapshotDir, filepath.FromSlash(name)))
	}
	timeout := e.timeoutFor(task.Request)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	logs := newLimitedBuffer(maxSandboxLogs)
	command := exec.CommandContext(runCtx, e.cfg.Python, args...)
	command.Stdout = logs
	command.Stderr = logs
	command.Env = append(command.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	runErr := command.Run()
	result.Logs = prependLogLine(strings.ReplaceAll(logs.String(), snapshotDir, "/workspace"), result.Logs)
	result.DurationMS = time.Since(started).Milliseconds()
	if runCtx.Err() == context.DeadlineExceeded {
		result.Error = fmt.Sprintf("static check timed out after %s", timeout)
		return result
	}
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		code := 0
		result.ExitCode = &code
	case errors.As(runErr, &exitErr):
		code := exitErr.ExitCode()
		result.ExitCode = &code
	default:
		result.Mode = SandboxModeUnsupported
		result.Error = fmt.Sprintf("static checker unavailable: %v", runErr)
	}
	return result
}

func (e *sandboxExecutor) dockerAvailable(ctx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(checkCtx, e.dockerBin, "version", "--format", "{{.Server.Version}}").CombinedOutput()
	return err == nil && strings.TrimSpace(string(output)) != ""
}

// prepareSandboxWorkspace copies one immutable revision to a fresh temp tree.
// Docker Desktop maps user temp files with readable Unix modes; mounting the
// shared data directory directly can be unreadable to UID 65534.
func (e *sandboxExecutor) prepareSandboxWorkspace(sourceHash string) (string, func(), error) {
	snapshot, err := e.workspace.RevisionTree(sourceHash)
	if err != nil {
		return "", nil, err
	}
	sourceDir, err := e.workspace.RevisionDir(sourceHash)
	if err != nil {
		return "", nil, err
	}
	targetDir, err := os.MkdirTemp("", "levier-sandbox-")
	if err != nil {
		return "", nil, fmt.Errorf("create sandbox workspace: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(targetDir) }
	for _, file := range snapshot.Files {
		if file.TooLarge {
			continue
		}
		source := filepath.Join(sourceDir, filepath.FromSlash(file.Path))
		data, err := os.ReadFile(source)
		if err != nil {
			cleanup()
			return "", nil, fmt.Errorf("read sandbox file %s: %w", file.Path, err)
		}
		target := filepath.Join(targetDir, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("create sandbox directory: %w", err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("write sandbox file %s: %w", file.Path, err)
		}
	}
	return targetDir, cleanup, nil
}

func (e *sandboxExecutor) removeContainer(taskID string) {
	removeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(removeCtx, e.dockerBin, "rm", "-f", sandboxContainerName(taskID)).Run()
}

func (e *sandboxExecutor) timeoutFor(request runnerstore.SandboxRequest) time.Duration {
	timeout := e.cfg.Timeout.Std()
	if request.TimeoutMS > 0 {
		timeout = time.Duration(request.TimeoutMS) * time.Millisecond
	}
	if timeout <= 0 {
		timeout = defaultSandboxTimeout
	}
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	return timeout
}

// sandboxDockerArgs builds the docker run arguments. Keeping it pure makes the
// hardening contract testable without a Docker daemon.
func sandboxDockerArgs(taskID string, request runnerstore.SandboxRequest, snapshotDir string, cfg SandboxConfig) ([]string, error) {
	image := strings.TrimSpace(request.Image)
	if image == "" {
		return nil, fmt.Errorf("sandbox image is required")
	}
	if len(request.Command) == 0 {
		return nil, fmt.Errorf("sandbox command is required")
	}
	memory := request.MemoryBytes
	if memory <= 0 {
		memory = cfg.MemoryBytes
	}
	nanoCPUs := request.NanoCPUs
	if nanoCPUs <= 0 {
		nanoCPUs = cfg.NanoCPUs
	}
	pids := request.PIDsLimit
	if pids <= 0 {
		pids = cfg.PIDsLimit
	}
	network := cfg.Network
	if network == "" {
		network = SandboxNetworkNone
	}
	cpus := strconv.FormatFloat(float64(nanoCPUs)/1e9, 'f', 2, 64)
	args := []string{
		"run", "--rm",
		"--name", sandboxContainerName(taskID),
		"--network", network,
		"--read-only",
		"--user", "65534:65534",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--ipc", "none",
		"--pids-limit", strconv.FormatInt(pids, 10),
		"--memory", strconv.FormatInt(memory, 10),
		"--cpus", cpus,
		"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=64m",
		"--mount", "type=bind,source=" + snapshotDir + ",target=/workspace,readonly",
		"--workdir", "/workspace",
		"--label", "levier.sandbox.task=" + taskID,
		"--env", "PYTHONDONTWRITEBYTECODE=1",
		image,
	}
	args = append(args, request.Command...)
	return args, nil
}

func sandboxContainerName(taskID string) string {
	clean := strings.TrimSpace(taskID)
	if clean == "" {
		return "levier-sandbox"
	}
	return "levier-sandbox-" + clean
}

func prependLogLine(logs, line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return logs
	}
	if logs == "" {
		return line + "\n"
	}
	return line + "\n" + logs
}

type limitedBuffer struct {
	max       int
	buffer    bytes.Buffer
	truncated bool
}

func newLimitedBuffer(max int) *limitedBuffer {
	return &limitedBuffer{max: max}
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	written := len(data)
	if b.max > 0 && b.buffer.Len() >= b.max {
		b.truncated = true
		return written, nil
	}
	if b.max > 0 && b.buffer.Len()+len(data) > b.max {
		remaining := b.max - b.buffer.Len()
		_, _ = b.buffer.Write(data[:remaining])
		b.truncated = true
		return written, nil
	}
	_, _ = b.buffer.Write(data)
	return written, nil
}

func (b *limitedBuffer) String() string {
	value := strings.TrimRight(b.buffer.String(), "\r\n")
	if b.truncated {
		value += "\n[truncated]"
	}
	return value
}

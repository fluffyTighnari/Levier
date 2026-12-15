// Levier — managed Runtime workspace environment tasks.
//
// Creating a workspace-local virtual environment runs inside the workspace
// container. The request returns immediately and the Console polls the task for
// bounded output, because pip installs can take longer than the HTTP timeout.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

const (
	runtimeEnvQueued    = "queued"
	runtimeEnvRunning   = "running"
	runtimeEnvCompleted = "completed"
	runtimeEnvFailed    = "failed"

	maxRuntimeEnvOutput = 256 << 10
)

// RuntimeEnvTask is one workspace venv initialization.
type RuntimeEnvTask struct {
	TaskID           string     `json:"task_id"`
	RuntimeName      string     `json:"runtime_name"`
	Status           string     `json:"status"`
	RequirementsPath string     `json:"requirements_path,omitempty"`
	Recreate         bool       `json:"recreate"`
	Output           string     `json:"output,omitempty"`
	Error            string     `json:"error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

// AdminRuntimeVenvRequest is POST /admin/runtimes/{name}/workspace/venv.
type AdminRuntimeVenvRequest struct {
	RequirementsPath string `json:"requirements_path,omitempty"`
	Recreate         bool   `json:"recreate,omitempty"`
}

type runtimeEnvTaskStore struct {
	mu    sync.Mutex
	tasks map[string]RuntimeEnvTask
}

func newRuntimeEnvTaskStore() *runtimeEnvTaskStore {
	return &runtimeEnvTaskStore{tasks: make(map[string]RuntimeEnvTask)}
}

func (s *runtimeEnvTaskStore) create(task RuntimeEnvTask) RuntimeEnvTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.TaskID] = task
	return task
}

func (s *runtimeEnvTaskStore) get(taskID string) (RuntimeEnvTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	return task, ok
}

func (s *runtimeEnvTaskStore) update(taskID string, mutate func(*RuntimeEnvTask)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	if !ok {
		return
	}
	mutate(&task)
	s.tasks[taskID] = task
}

func (s *Server) handleAdminRuntimeVenvCreate(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	var request AdminRuntimeVenvRequest
	if _, ok := s.readJSONBody(w, r, &request, false); !ok {
		return
	}
	request.RequirementsPath = strings.TrimSpace(request.RequirementsPath)
	if request.RequirementsPath == "" {
		request.RequirementsPath = "requirements.txt"
	}
	if _, err := workspace.NormalizePath(request.RequirementsPath); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "requirements_path must be a safe workspace-relative path", false)
		return
	}
	now := time.Now().UTC()
	task := s.envTasks.create(RuntimeEnvTask{
		TaskID:           "rtenv_" + id.New(),
		RuntimeName:      runtime.RuntimeName,
		Status:           runtimeEnvQueued,
		RequirementsPath: request.RequirementsPath,
		Recreate:         request.Recreate,
		CreatedAt:        now,
	})
	go s.runRuntimeVenvTask(task, runtime, containers)
	s.logAdminAction(r, "runtime.venv", "runtime", runtime.RuntimeName,
		"task", task.TaskID, "requirements", request.RequirementsPath, "recreate", request.Recreate)
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) handleAdminRuntimeVenvTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	task, ok := s.envTasks.get(strings.TrimSpace(r.PathValue("task_id")))
	if !ok {
		writeErrorCode(w, errs.CodeRuntimeEnvTaskNotFound, "runtime environment task not found", false)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) runRuntimeVenvTask(task RuntimeEnvTask, runtime runtimestore.Runtime, containers RuntimeContainerManager) {
	s.envTasks.update(task.TaskID, func(current *RuntimeEnvTask) {
		current.Status = runtimeEnvRunning
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	script := runtimeVenvScript(task.RequirementsPath, task.Recreate)
	result, err := containers.RunWorkspaceCommand(ctx, runtime, script, 15*time.Minute)
	now := time.Now().UTC()
	s.envTasks.update(task.TaskID, func(current *RuntimeEnvTask) {
		current.Output = truncateRuntimeEnvOutput(result.Output)
		current.CompletedAt = &now
		switch {
		case err != nil:
			current.Status = runtimeEnvFailed
			current.Error = err.Error()
		case result.ExitCode != 0:
			current.Status = runtimeEnvFailed
			current.Error = fmt.Sprintf("venv setup exited with code %d", result.ExitCode)
		default:
			current.Status = runtimeEnvCompleted
		}
	})
	if err != nil {
		s.log.Warn("runtime venv task failed", "runtime", runtime.RuntimeName, "task", task.TaskID, "err", err)
		return
	}
	s.log.Info("runtime venv task finished", "runtime", runtime.RuntimeName,
		"task", task.TaskID, "exit_code", result.ExitCode)
}

func runtimeVenvScript(requirementsPath string, recreate bool) string {
	recreateFlag := "0"
	if recreate {
		recreateFlag = "1"
	}
	requirements := shellQuote(requirementsPath)
	missingMessage := shellQuote("requirements file not found: " + requirementsPath + "; created .venv without installing dependencies")
	return fmt.Sprintf(`set -eu
if [ -L .venv ]; then
  echo ".venv is a symlink; refusing to create or replace it"
  exit 1
fi
if [ "%s" = "1" ]; then
  python -m venv --clear --system-site-packages .venv
else
  python -m venv --system-site-packages .venv
fi
if [ -f %s ]; then
  .venv/bin/pip install --disable-pip-version-check -r %s
else
  echo %s
fi
if .venv/bin/python -c 'import levier_runtime' >/dev/null 2>&1; then
  echo "levier_runtime import: ok"
else
  echo "warning: levier_runtime is not importable in .venv; install the Levier runtime SDK or use a venv with system site packages"
fi
`, recreateFlag, requirements, requirements, missingMessage)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func truncateRuntimeEnvOutput(output string) string {
	if len(output) <= maxRuntimeEnvOutput {
		return output
	}
	return output[:maxRuntimeEnvOutput] + "\n[output truncated]"
}
